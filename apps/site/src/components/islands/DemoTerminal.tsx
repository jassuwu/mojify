import { useEffect, useLayoutEffect, useRef, useState } from "react";
import { commands, tokenize, type TokenKind } from "../../lib/commands";
import { FilmPlayer, type Look } from "../../lib/film";

/**
 * Renders Mojify's .ansi character frame (truecolor SGR escapes parsed to
 * colored <span>s at build time) in the same IBM BIOS font Mojify draws its
 * exports with (square 8x8 cells), then scales it to fill the panel like the
 * other format demos. The characters are real, selectable text.
 */
function AnsiArt({ html }: { html: string }) {
  const boxRef = useRef<HTMLDivElement>(null);
  const preRef = useRef<HTMLPreElement>(null);
  useLayoutEffect(() => {
    const box = boxRef.current;
    const pre = preRef.current;
    if (!box || !pre) return;
    const fit = () => {
      // offsetWidth/Height are the unscaled layout size (transforms don't affect
      // them), so the cover ratio is always measured against the real grid.
      const pw = pre.offsetWidth;
      const ph = pre.offsetHeight;
      if (!pw || !ph) return;
      const s = Math.max(box.clientWidth / pw, box.clientHeight / ph); // cover
      // translate(-50%,-50%) anchors the pre's center on the box center, which
      // stays correct even while it overflows (a plain grid-center would shove an
      // overflowing child to a corner).
      pre.style.transform = `translate(-50%, -50%) scale(${s})`;
    };
    fit();
    // observe the box (panel resizes) AND the pre (its layout size jumps when the
    // IBM font finishes loading) so the fit is always correct, no timing flash.
    const ro = new ResizeObserver(fit);
    ro.observe(box);
    ro.observe(pre);
    document.fonts?.ready.then(fit);
    return () => ro.disconnect();
  }, [html]);
  return (
    <div ref={boxRef} className="relative h-full w-full overflow-hidden">
      <pre
        ref={preRef}
        className="absolute left-1/2 top-1/2 m-0 whitespace-pre text-offwhite"
        // Mx437 is a square bitmap face: one glyph advances exactly 1em and the
        // line box is 1em tall, so cells are already square (the 8x8 grid Mojify
        // draws its own exports with). No letter-spacing needed.
        style={{ fontFamily: '"Mx437", monospace', fontSize: "12px", lineHeight: 1, letterSpacing: 0, transformOrigin: "center", transform: "translate(-50%, -50%)" }}
        aria-hidden="true"
        dangerouslySetInnerHTML={{ __html: html }}
      />
    </div>
  );
}

interface Props {
  probeHtml: string;
  doctorHtml: string;
  ansiHtml: string;
}

type TabKey = "play" | "probe" | "export" | "doctor";

const EYE = "/assets/film/eye.film";
const FOOD = "/assets/film/food.film";

const RECIPES: { key: Look; src: string; poster: string; cmd: { raw: string } }[] = [
  { key: "default", src: "/assets/recipes/default.mp4", poster: "/assets/recipes/default-poster.webp", cmd: commands.play },
  { key: "mono", src: "/assets/recipes/mono.mp4", poster: "/assets/recipes/mono-poster.webp", cmd: commands.playMono },
  { key: "ascii", src: "/assets/recipes/ascii.mp4", poster: "/assets/recipes/ascii-poster.webp", cmd: commands.playAscii },
  { key: "blocks", src: "/assets/recipes/blocks.mp4", poster: "/assets/recipes/blocks-poster.webp", cmd: commands.playBlocks },
];

const FORMATS = [
  { key: "video", label: ".mp4", kind: "video", note: "keeps source audio", src: "/assets/export/spirited.mp4", poster: "/assets/export/spirited-poster.webp", cmd: commands.exportVideo },
  { key: "gif", label: ".gif", kind: "video", note: "no audio", src: "/assets/export/spirited.mp4", poster: "/assets/export/spirited-poster.webp", cmd: commands.exportGif },
  { key: "image", label: ".png", kind: "image", note: "one frame", src: "/assets/export/spirited.mp4", poster: "/assets/export/spirited-poster.webp", cmd: commands.exportImage },
  { key: "ansi", label: ".ansi", kind: "ansi", note: "truecolor, selectable text", cmd: commands.exportAnsi },
];

const TABS: { key: TabKey; desc: string }[] = [
  { key: "play", desc: "plays a local video or a yt-dlp link in your terminal, with color and audio." },
  { key: "export", desc: "writes the output to a file. the extension sets the format. video keeps audio; gif and apng don't. no webp." },
  { key: "probe", desc: "prints what a file is before you convert it: size, fps, frames, audio, and the text grid." },
  { key: "doctor", desc: "checks for ffmpeg, ffprobe, ffplay, and yt-dlp." },
];

const KIND: Record<TokenKind, string> = {
  program: "text-mint font-bold",
  subcommand: "text-mint",
  flag: "text-offwhite/80",
  recipe: "text-mint",
  string: "text-prompt",
  arg: "text-offwhite/70",
};

function usePrefersReducedMotion() {
  const [reduce, setReduce] = useState(false);
  useEffect(() => {
    const mq = window.matchMedia("(prefers-reduced-motion: reduce)");
    const sync = () => setReduce(mq.matches);
    sync();
    mq.addEventListener("change", sync);
    return () => mq.removeEventListener("change", sync);
  }, []);
  return reduce;
}

function CmdLine({ raw }: { raw: string }) {
  return (
    <code className="t-mono-cmd block min-w-0 overflow-x-auto whitespace-nowrap [scrollbar-width:none]">
      <span className="mr-2 select-none text-prompt">$</span>
      {tokenize(raw).map((t, i) => (
        <span key={i} className={KIND[t.kind]}>
          {i > 0 ? " " : ""}
          {t.text}
        </span>
      ))}
    </code>
  );
}

interface FilmProps {
  /** the characters */
  src: string;
  look?: Look;
  /** one picture that doesn't move */
  still?: boolean;
  label: string;
  /** shown until the characters are there, and the video for a browser that can't play them */
  poster: string;
  video: string;
}

const nothingSelected = () => getSelection()?.isCollapsed ?? true;

/**
 * A film played as real characters. A click stops it, and then its text can be selected.
 */
function Film({ src, look = "default", still = false, label, poster, video }: FilmProps) {
  const boxRef = useRef<HTMLDivElement>(null);
  const canvasRef = useRef<HTMLCanvasElement>(null);
  const textRef = useRef<HTMLPreElement>(null);
  const playerRef = useRef<FilmPlayer>(null);
  const [state, setState] = useState<"loading" | "ready" | "failed">("loading");
  const reduce = usePrefersReducedMotion();
  const [stopped, setStopped] = useState<boolean>();
  const paused = still || (stopped ?? reduce);
  const [held, setHeld] = useState(false);
  const pressed = useRef(false);
  const [seen, setSeen] = useState(false);

  useEffect(() => {
    const box = boxRef.current!;
    const player = new FilmPlayer(box, canvasRef.current!, textRef.current!);
    let gone = false;
    player.open(src).then(
      () => {
        if (gone) return player.close();
        playerRef.current = player;
        setState("ready");
      },
      () => !gone && setState("failed"),
    );
    const io = new IntersectionObserver(([e]) => setSeen(e.isIntersecting));
    io.observe(box);
    return () => {
      gone = true;
      io.disconnect();
      player.close();
      playerRef.current = null;
    };
  }, [src]);

  useEffect(() => playerRef.current?.setLook(look), [look, state]);

  const run = state === "ready" && seen && !paused && !held;
  useEffect(() => {
    if (run) playerRef.current?.play();
    else playerRef.current?.pause();
  }, [run, state]);

  /* While text is selected the film waits. */
  useEffect(() => {
    if (!held) return;
    const release = (e: Event) => {
      if (e.type === "pointerup") pressed.current = false;
      if (!pressed.current && nothingSelected()) setHeld(false);
    };
    document.addEventListener("pointerup", release);
    document.addEventListener("selectionchange", release);
    return () => {
      document.removeEventListener("pointerup", release);
      document.removeEventListener("selectionchange", release);
    };
  }, [held]);

  if (state === "failed")
    return paused ? (
      <img src={poster} alt={label} className="h-full w-full object-cover" />
    ) : (
      <video poster={poster} src={video} muted loop playsInline autoPlay aria-label={label} className="h-full w-full object-cover" />
    );
  return (
    <div
      ref={boxRef}
      className="group/film relative h-full w-full overflow-hidden"
      onPointerDown={(e) => {
        if (e.pointerType !== "mouse" || e.target !== textRef.current) return;
        /* The text has to be there before the browser looks for what was pressed. */
        playerRef.current?.pause();
        pressed.current = true;
        setHeld(true);
      }}
      onClick={(e) => {
        if (!still && e.target === textRef.current && nothingSelected()) setStopped(!paused);
      }}
    >
      {state === "loading" && <img src={poster} alt="" className="absolute inset-0 h-full w-full object-cover" />}
      <canvas ref={canvasRef} role="img" aria-label={label} className="absolute max-w-none" />
      <pre ref={textRef} aria-hidden="true" className="film-text absolute m-0 whitespace-pre" />
      {!still && state === "ready" && (
        <button
          type="button"
          onClick={() => setStopped(!paused)}
          className={
            "t-mono absolute bottom-3 right-3 rounded-md bg-field/70 px-2 py-1 text-prompt backdrop-blur-sm transition-opacity duration-150 hover:text-mint focus-visible:opacity-100 group-hover/film:opacity-100 " +
            (paused ? "opacity-100" : "opacity-0")
          }
        >
          {paused ? "resume" : "pause"}
        </button>
      )}
    </div>
  );
}

export default function DemoTerminal({ probeHtml, doctorHtml, ansiHtml }: Props) {
  const [tab, setTab] = useState<TabKey>("play");
  const [picked, setPicked] = useState({ play: 0, export: 0 });
  /* The mouse over a look or a format shows it, a click keeps it. */
  const [peek, setPeek] = useState<number>();
  const recipe = tab === "play" ? (peek ?? picked.play) : picked.play;
  const format = tab === "export" ? (peek ?? picked.export) : picked.export;

  const active =
    tab === "play"
      ? RECIPES[recipe].cmd
      : tab === "export"
        ? FORMATS[format].cmd
        : tab === "probe"
          ? commands.probe
          : commands.doctor;
  const desc = TABS.find((t) => t.key === tab)!.desc;

  function output() {
    if (tab === "play") {
      const r = RECIPES[recipe];
      return (
        <Film key="eye" src={EYE} look={r.key} video={r.src} poster={r.poster} label={`A clip played with the ${r.key} recipe.`} />
      );
    }
    if (tab === "export") {
      const f = FORMATS[format];
      return (
        <>
          {f.kind !== "ansi" && (
            <Film key={f.kind} src={FOOD} still={f.kind === "image"} video={f.src!} poster={f.poster!} label={`Output exported to ${f.label}.`} />
          )}
          {f.kind === "ansi" && (
            <AnsiArt html={ansiHtml} />
          )}
          <span className="t-mono absolute right-3 top-3 rounded-md bg-field/70 px-2 py-1 text-prompt backdrop-blur-sm">
            {f.label} · {f.note}
          </span>
        </>
      );
    }
    const html = tab === "probe" ? probeHtml : doctorHtml;
    return (
      <div className="h-full w-full overflow-auto p-6 sm:p-8">
        <pre className="t-mono-cmd whitespace-pre-wrap break-words leading-[1.85] text-offwhite/90" dangerouslySetInnerHTML={{ __html: html }} />
      </div>
    );
  }

  const subChips =
    tab === "play"
      ? RECIPES.map((r, i) => ({ label: r.key, on: i === recipe, set: () => setPicked({ ...picked, play: i }) }))
      : tab === "export"
        ? FORMATS.map((f, i) => ({ label: f.label, on: i === format, set: () => setPicked({ ...picked, export: i }) }))
        : [];

  return (
    <div className="demo-grid">
      {/* command menu */}
      <div role="tablist" aria-label="Mojify commands" className="flex flex-wrap gap-2 [grid-area:tabs]">
        {TABS.map((t) => {
          const on = t.key === tab;
          return (
            <button
              key={t.key}
              type="button"
              role="tab"
              aria-selected={on}
              onClick={() => {
                setTab(t.key);
                setPeek(undefined);
              }}
              className={
                "t-mono-cmd rounded-lg border px-4 py-2 transition-colors duration-150 " +
                (on ? "border-mint/70 bg-mint/[0.06] text-mint" : "border-hairline text-prompt hover:border-prompt/50 hover:text-offwhite")
              }
            >
              {t.key}
            </button>
          );
        })}
      </div>

      {/* terminal */}
      <div className="term mt-4 overflow-hidden [grid-area:term]">
        <div className="term__bar">
          <span className="term__dot" />
          <span className="term__dot" />
          <span className="term__dot" />
          <span className="t-mono ml-2 text-prompt">~/mojify ❯ {tab}</span>
          <div className="ml-auto flex items-center">
            <button
              type="button"
              data-copy={active.raw}
              aria-label={`Copy: ${active.raw}`}
              className="copy-btn inline-flex shrink-0 items-center gap-1.5 rounded-md border border-hairline px-2 py-1 text-prompt transition-colors hover:border-mint/50 hover:text-mint"
            >
              <span className="copy-idle">
                <svg width="13" height="13" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
                  <rect x="9" y="9" width="11" height="11" rx="2" />
                  <path d="M5 15V5a2 2 0 0 1 2-2h10" />
                </svg>
              </span>
              <span className="copy-done text-mint">
                <svg width="13" height="13" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2.5" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
                  <path d="M20 6 9 17l-5-5" />
                </svg>
              </span>
              <span data-live className="sr-only" aria-live="polite" />
            </button>
          </div>
        </div>
        <div className="p-4 sm:p-5">
          <CmdLine raw={active.raw} />
          <div className="relative mt-4 aspect-video overflow-hidden rounded-lg border border-hairline bg-field">
            {output()}
          </div>
        </div>
      </div>

      <p className="t-body mt-5 text-offwhite/75 [grid-area:desc]">{desc}</p>

      {/* contextual sub-options: next to the commands, or last on a phone */}
      {subChips.length > 0 && (
        <div className="mt-4 flex flex-wrap items-center gap-2 [grid-area:looks] md:mt-0 md:justify-end">
          {subChips.map((c, i) => (
            <button
              key={c.label}
              type="button"
              onMouseEnter={() => setPeek(i)}
              onMouseLeave={() => setPeek(undefined)}
              onClick={c.set}
              aria-pressed={c.on}
              className={
                "t-mono rounded-md border px-3 py-1.5 transition-colors duration-150 " +
                (c.on ? "border-mint/70 text-mint" : "border-hairline text-prompt hover:border-prompt/50 hover:text-offwhite")
              }
            >
              {c.label}
            </button>
          ))}
        </div>
      )}
    </div>
  );
}
