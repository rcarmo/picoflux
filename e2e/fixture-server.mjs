import { createServer } from "node:http";
import { readFile } from "node:fs/promises";
import { resolve } from "node:path";
const root = process.cwd();
const types = {".xml":"application/rss+xml",".svg":"image/svg+xml",".html":"text/html"};
const refreshRequests = new Map();
createServer(async (req,res) => {
  try {
    const url = new URL(req.url, "http://localhost");
    const path = decodeURIComponent(url.pathname);
    if (path === "/fixtures/perf.xml") {
      const items = Array.from({length: 240}, (_, index) => {
        const sequence = String(index + 1).padStart(3, "0");
        const hour = String(23 - (index % 24)).padStart(2, "0");
        return `<item><title>Performance story ${sequence}</title><link>http://127.0.0.1:8096/fixtures/reader.html?perf=${sequence}</link><guid>perf-${sequence}</guid><pubDate>Mon, 30 Nov 2026 ${hour}:00:00 GMT</pubDate><description><![CDATA[<p>Deterministic retained-list performance story ${sequence} with preview text, metadata and a stable DOM shape for pane navigation.</p>]]></description></item>`;
      }).join("");
      res.writeHead(200,{"content-type":"application/rss+xml"});res.end(`<?xml version="1.0"?><rss version="2.0"><channel><title>Reeder Performance Feed</title><link>http://127.0.0.1:8096/</link><description>Performance gate fixture</description>${items}</channel></rss>`);
      return;
    }
    if (path === "/fixtures/refresh.xml") {
      const key = url.searchParams.get("audit") || "default";
      const requestNumber = (refreshRequests.get(key) || 0) + 1;
      refreshRequests.set(key, requestNumber);
      const inserted = requestNumber > 1 ? '<item><title>Inserted by refresh</title><link>http://127.0.0.1:8096/fixtures/reader.html?inserted=1</link><guid>refresh-inserted-1</guid><pubDate>Tue, 01 Dec 2026 13:00:00 GMT</pubDate><description><![CDATA[<p>Visible after the real feed refresh.</p>]]></description></item>' : "";
      const body = `<?xml version="1.0"?><rss version="2.0"><channel><title>Refresh Feed</title><link>http://127.0.0.1:8096/</link><description>Refresh mutation fixture</description>${inserted}<item><title>Original refresh entry</title><link>http://127.0.0.1:8096/fixtures/reader.html?original=1</link><guid>refresh-original-1</guid><pubDate>Mon, 30 Nov 2026 12:00:00 GMT</pubDate><description><![CDATA[<p>Present before refresh.</p>]]></description></item></channel></rss>`;
      res.writeHead(200,{"content-type":"application/rss+xml"});res.end(body);
      return;
    }
    const file = resolve(root, "." + path);
    const body = await readFile(file);
    res.writeHead(200,{"content-type":types[path.slice(path.lastIndexOf("."))] || "application/octet-stream"});res.end(body);
  } catch { res.writeHead(404);res.end("not found"); }
}).listen(8096,"127.0.0.1");
