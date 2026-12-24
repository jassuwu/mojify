import { expect, test } from "bun:test";
import { step, unpack } from "./film";

for (const [name, cols, rows, pictures] of [
  ["eye", 160, 90, 120],
  ["food", 113, 64, 144],
] as const) {
  test(`${name}.film is whole`, async () => {
    const file = Bun.file(
      new URL(`../../public/assets/film/${name}.film`, import.meta.url),
    );
    const film = unpack(
      Bun.gunzipSync(new Uint8Array(await file.arrayBuffer())).slice().buffer,
    );
    expect([film.cols, film.rows, film.pictures, film.fps]).toEqual([
      cols,
      rows,
      pictures,
      24,
    ]);
    const [skips, chars, ...colors] = film.lists;
    for (const list of colors) expect(list.length).toBe(chars.length);
    expect(Math.max(...new Set(chars))).toBeLessThan(14);
    /* One skip before every change and one over the rest of every picture. */
    expect(skips.filter((byte) => byte < 0x80).length).toBe(
      chars.length + pictures,
    );
  });
}

test("a brightness gets the character mojify gives it", () => {
  /* The anchors of packages/core/internal/render: black, the darkest dot, the middle, white. */
  const at = (v: number, row: string): string =>
    row[step(v, v, v, row.length - 1)];
  const seen = [0, 73, 74, 127, 128, 255];
  expect(seen.map((v) => at(v, " .;coPO?#@")).join("")).toBe("  .oP@");
  expect(seen.map((v) => at(v, " ░▒▓█")).join("")).toBe("   ▒▒█");
});
