// A vite server for the screen, as `make dev` runs one, but on a free port and
// with its cache in the test's folder, so it does not meet a `make dev` that is
// running. No source file is touched: what a saved file would make vite send
// is sent on request. Lines written to <out>/cmd:
//   update   app.css changed (a hot update)
//   reload   something changed that needs the whole page again
//   restart  vite stops, and comes back at the same port 1.5 s later
//
//   node dev_server.mjs <frontend folder> <out folder>
import { existsSync, readFileSync, writeFileSync } from "node:fs";
import { join, resolve } from "node:path";
import { pathToFileURL } from "node:url";

const root = resolve(process.argv[2]), out = resolve(process.argv[3]);
const { createServer } = await import(pathToFileURL(join(root, "node_modules/vite/dist/node/index.js")).href);

let port = 0;
async function start() {
  const s = await createServer({
    root,
    configFile: join(root, "vite.config.ts"),
    configLoader: "runner", // writes no temporary file next to the config
    cacheDir: join(out, "vite-cache"),
    server: { host: "127.0.0.1", port: port || 45000 + Math.floor(Math.random() * 10000), strictPort: port !== 0 },
    logLevel: "warn",
    // WebKit keeps no resource timings at wails://, so hot updates are seen here
    plugins: [{
      name: "test-log",
      configureServer(s) {
        s.middlewares.use((req, _res, next) => {
          if (/^\/src\/app\.css\?t=/.test(req.url)) console.log("hot update asked", req.url);
          next();
        });
      },
    }],
  });
  s.ws.on("connection", () => console.log("connected"));
  await s.listen();
  port = s.httpServer.address().port;
  return s;
}

let server = await start();
console.log(`port ${port}`);

const cmd = join(out, "cmd");
if (!existsSync(cmd)) writeFileSync(cmd, "");
let done = 0;
for (;;) {
  await new Promise((r) => setTimeout(r, 50));
  const lines = readFileSync(cmd, "utf8").split("\n").filter(Boolean);
  for (; done < lines.length; done++) {
    const c = lines[done];
    if (c === "update")
      server.ws.send({ type: "update", updates: [{ type: "js-update", path: "/src/app.css", acceptedPath: "/src/app.css", timestamp: Date.now() }] });
    if (c === "reload") server.ws.send({ type: "full-reload", path: "*" });
    if (c === "restart") {
      await server.close();
      await new Promise((r) => setTimeout(r, 1500));
      server = await start();
    }
    console.log("did", c);
  }
}
