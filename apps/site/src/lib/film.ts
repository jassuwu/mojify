/**
 * A film made of characters: for every cell which character is in it and in what colour, picture by picture.
 * `packages/core/cmd/_recover` writes them, and says what is in the file.
 *
 * What is stored is the default look. The other three are made from it the way mojify makes them, from how
 * bright a cell is, so changing the look never leaves the moment you are watching.
 */
export type Look = "default" | "mono" | "ascii" | "blocks";

const RAMP = " .;coPO?#@|/-\\"; // the last four are the edges
const ASCII = " .:-=+*#%@";
const BLOCKS = " ░▒▓█";
const FONT = '"Mx437"'; // what mojify draws its exports with
const WHITE = "#fff";

interface Film {
  cols: number;
  rows: number;
  pictures: number;
  fps: number;
  /** How many cells to skip to the next one that changed, the character it has now, and what to add to its colour. */
  lists: Uint8Array[];
}

async function read(src: string): Promise<Film> {
  const res = await fetch(src);
  if (!res.ok || !res.body) throw new Error(`${src}: ${res.status}`);
  return unpack(
    await new Response(
      res.body.pipeThrough(new DecompressionStream("gzip")),
    ).arrayBuffer(),
  );
}

export function unpack(raw: ArrayBuffer): Film {
  const view = new DataView(raw);
  const [cols, rows, pictures, fps] = [0, 2, 4, 6].map((at) =>
    view.getUint16(at, true),
  );
  const lists: Uint8Array[] = [];
  for (let at = 8; lists.length < 5; at += lists.at(-1)!.length) {
    lists.push(new Uint8Array(raw, at + 4, view.getUint32(at, true)));
    at += 4;
  }
  return { cols, rows, pictures, fps, lists };
}

const films = new Map<string, Promise<Film>>();

function load(src: string): Promise<Film> {
  if (!films.has(src)) films.set(src, read(src));
  return films.get(src)!;
}

/** mojify's curve: how far up a row of characters a brightness is. */
export function step(
  red: number,
  green: number,
  blue: number,
  last: number,
): number {
  const n = (0.299 * red + 0.587 * green + 0.114 * blue) / 255;
  return Math.round(
    (n < 0.5 ? 0.5 * (n * 2) ** 4 : 1 - 0.5 * ((1 - n) * 2) ** 4) * last,
  );
}

export class FilmPlayer {
  private film?: Film;
  private look: Look = "default";
  private chars = new Uint8Array(0);
  private colors = new Uint8Array(0);
  private picture = -1;
  /** Where the next change is in the lists. */
  private at = { skip: 0, cell: 0 };
  private size = 0;
  private ascent = 0;
  private playing = false;
  private frame = 0;
  private begun = 0;
  private ctx: CanvasRenderingContext2D;
  private resize = new ResizeObserver(() => this.fit());

  /** `text` lies over the canvas and holds the same characters while the film stands still, to be selected. */
  constructor(
    private box: HTMLElement,
    private canvas: HTMLCanvasElement,
    private text: HTMLElement,
  ) {
    this.ctx = canvas.getContext("2d")!;
  }

  async open(src: string): Promise<void> {
    const [film] = await Promise.all([
      load(src),
      document.fonts.load(`16px ${FONT}`, RAMP + BLOCKS),
    ]);
    this.film = film;
    this.chars = new Uint8Array(film.cols * film.rows);
    this.colors = new Uint8Array(film.cols * film.rows * 3);
    this.show(0);
    this.resize.observe(this.box);
  }

  close(): void {
    this.pause();
    this.resize.disconnect();
  }

  setLook(look: Look): void {
    if (look === this.look) return;
    this.look = look;
    this.drawAll();
  }

  play(): void {
    if (this.playing || !this.film) return;
    const { fps, pictures } = this.film;
    this.playing = true;
    this.text.textContent = "";
    this.begun = performance.now() - (this.picture / fps) * 1000;
    const tick = (now: number): void => {
      this.show(
        Math.max(0, Math.floor(((now - this.begun) / 1000) * fps)) % pictures,
      );
      this.frame = requestAnimationFrame(tick);
    };
    this.frame = requestAnimationFrame(tick);
  }

  pause(): void {
    cancelAnimationFrame(this.frame);
    this.playing = false;
    this.write();
  }

  /** Every cell a whole number of the screen's own pixels, as in a terminal, so that nothing is blurred. */
  private fit(): void {
    if (!this.film) return;
    const { cols, rows } = this.film;
    const dpr = window.devicePixelRatio || 1;
    const box = this.box.getBoundingClientRect();
    const exact = Math.max((box.width * dpr) / cols, (box.height * dpr) / rows);
    /* Fill the box if that cuts off next to nothing, otherwise stay inside it. */
    const cell = Math.max(
      1,
      Math.ceil(exact) / exact < 1.07 ? Math.ceil(exact) : Math.floor(exact),
    );
    const place = (start: number, room: number, count: number): string =>
      `${Math.round(start * dpr + (room * dpr - count * cell) / 2) / dpr - start}px`;
    for (const el of [this.canvas, this.text]) {
      el.style.width = `${(cols * cell) / dpr}px`;
      el.style.height = `${(rows * cell) / dpr}px`;
      el.style.left = place(box.left, box.width, cols);
      el.style.top = place(box.top, box.height, rows);
    }
    this.text.style.fontSize = `${cell / dpr}px`;
    if (cell === this.size) return;
    this.size = cell;
    this.canvas.width = cols * cell;
    this.canvas.height = rows * cell;
    this.ctx.font = `${cell}px ${FONT}`;
    const { fontBoundingBoxAscent: up, fontBoundingBoxDescent: down } =
      this.ctx.measureText("@");
    this.ascent = Math.round((cell * up) / (up + down));
    this.drawAll();
  }

  private show(picture: number): void {
    if (picture === this.picture) return;
    const { cols, rows, lists } = this.film!;
    const again = picture < this.picture;
    if (again) {
      this.picture = -1;
      this.at = { skip: 0, cell: 0 };
      this.chars.fill(0);
      this.colors.fill(0);
    }
    const [skips, chars, ...colors] = lists;
    const changed: number[] = [];
    while (this.picture < picture) {
      this.picture++;
      for (let i = 0; ; i++) {
        let skip = 0;
        for (let shift = 0, byte = 0x80; byte & 0x80; shift += 7) {
          byte = skips[this.at.skip++];
          skip |= (byte & 0x7f) << shift;
        }
        i += skip;
        if (i >= cols * rows) break;
        this.chars[i] = chars[this.at.cell];
        colors.forEach(
          (list, k) => (this.colors[i * 3 + k] += list[this.at.cell]),
        );
        this.at.cell++;
        changed.push(i);
      }
    }
    if (again) this.drawAll();
    else for (const i of changed) this.draw(i);
  }

  private cell(i: number): [char: string, color: string] {
    const char = this.chars[i];
    if (!char) return [" ", WHITE];
    const [r, g, b] = this.colors.subarray(i * 3, i * 3 + 3);
    if (this.look === "mono") return [RAMP[char], WHITE];
    if (this.look === "ascii")
      return [ASCII[char < 10 ? char : step(r, g, b, 9)], WHITE];
    return [
      this.look === "blocks" ? BLOCKS[step(r, g, b, 4)] : RAMP[char],
      `rgb(${r},${g},${b})`,
    ];
  }

  private draw(i: number): void {
    const { size, ctx } = this;
    if (!size) return;
    const x = (i % this.film!.cols) * size;
    const y = Math.floor(i / this.film!.cols) * size;
    const [char, color] = this.cell(i);
    ctx.clearRect(x, y, size, size);
    if (char === " ") return;
    ctx.fillStyle = color;
    /* The font's full block can leave a hair of background at its edges. */
    if (char === "█") ctx.fillRect(x, y, size, size);
    else ctx.fillText(char, x, y + this.ascent);
  }

  private drawAll(): void {
    for (let i = 0; i < this.chars.length; i++) this.draw(i);
    if (!this.playing) this.write();
  }

  private write(): void {
    if (!this.film) return;
    const { cols, rows } = this.film;
    this.text.textContent = Array.from({ length: rows }, (_, y) =>
      Array.from({ length: cols }, (_, x) => this.cell(y * cols + x)[0]).join(
        "",
      ),
    ).join("\n");
  }
}
