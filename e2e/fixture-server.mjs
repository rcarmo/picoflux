import { createServer } from "node:http";
import { readFile } from "node:fs/promises";
import { resolve } from "node:path";
const root = process.cwd();
const types = {".xml":"application/rss+xml",".svg":"image/svg+xml",".html":"text/html"};
createServer(async (req,res) => {
  try {
    const path = decodeURIComponent(new URL(req.url, "http://localhost").pathname);
    const file = resolve(root, "." + path);
    const body = await readFile(file);
    res.writeHead(200,{"content-type":types[path.slice(path.lastIndexOf("."))] || "application/octet-stream"});res.end(body);
  } catch { res.writeHead(404);res.end("not found"); }
}).listen(8096,"127.0.0.1");
