// Shows bytes in xterm.js and keeps a picture of them, to hold against ours. Run it in a folder that has
// xterm.js and the bytes in it; docs/qa/lab.md has the steps. It listens to this machine only.
const here = process.cwd();

Bun.serve({
  port: 4451,
  hostname: "127.0.0.1",
  async fetch(req) {
    const url = new URL(req.url);
    if (req.method === "POST" && url.pathname === "/shot") {
      const name = (url.searchParams.get("name") ?? "shot").replace(/[^a-z0-9.-]/gi, "_");
      await Bun.write(`${here}/${name}.png`, await req.arrayBuffer());
      return new Response("ok");
    }
    const path = url.pathname === "/" ? `${import.meta.dir}/index.html` : here + url.pathname;
    const file = Bun.file(path);
    return (await file.exists()) ? new Response(file) : new Response("no", { status: 404 });
  },
});
console.log("http://127.0.0.1:4451/?file=/card.ans&size=120x24&px=14&name=card   then look for card.png here");
