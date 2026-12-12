// cdlock.dev: the explainer page, /pricing, and Markdown for agents. /docs and
// every other path forward to the TestifySec docs.
const DOCS_HOME = "https://www.testifysec.com/docs/";
const DOCS_CDLOCK = "https://www.testifysec.com/docs/cdlock/";

const ASSETS = new Set(["/", "/index.html", "/pricing", "/pricing/", "/pricing.html", "/start", "/start/", "/start.html", "/style.css", "/app.js", "/favicon.svg",
  "/fonts/dm-sans-latin-wght-normal.woff2", "/fonts/dm-mono-latin-400-normal.woff2", "/fonts/dm-mono-latin-500-normal.woff2",
  // For agents (site/agents, written by site/build_examples.py).
  "/llms.txt", "/llms-full.txt", "/start.md", "/why.md", "/index.md", "/pricing.md", "/robots.txt", "/sitemap.xml", "/install.sh",
  // The in-browser checker (cmd/cdlock-wasm) and its samples.
  "/check/cdlock.wasm", "/check/wasm_exec.js", "/check/samples.json"]);
// The walkthrough films, their recordings and narration (site/walkthrough),
// and one Markdown page per example.
const MEDIA = /^\/(og\/[a-z]+\.png|casts\/[a-z0-9-]+\.cast|narration\/[a-z0-9-]+\.mp3|films\/[a-z0-9-]+(\.html)?|examples\/[a-z0-9-]+\.md)$/;
// A page's Markdown twin, for a client that asks for text/markdown.
const MARKDOWN = { "/": "/index.md", "/index.html": "/index.md", "/pricing": "/pricing.md", "/pricing.html": "/pricing.md", "/start": "/start.md", "/start.html": "/start.md" };
// Where an agent finds the Markdown, the index and the docs (RFC 8288).
const LINK = '</index.md>; rel="alternate"; type="text/markdown", </llms.txt>; rel="describedby"; type="text/plain", ' +
  '<https://www.testifysec.com/docs/cdlock/>; rel="service-doc", </sitemap.xml>; rel="sitemap"; type="application/xml"';

const SECURITY_HEADERS = {
  "content-security-policy":
    "default-src 'none'; script-src 'self' 'wasm-unsafe-eval'; style-src 'self'; font-src 'self'; img-src 'self' data:; media-src 'self'; connect-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'",
  "strict-transport-security": "max-age=63072000; includeSubDomains; preload",
  "x-content-type-options": "nosniff",
  "referrer-policy": "strict-origin-when-cross-origin",
  "permissions-policy": "camera=(), microphone=(), geolocation=(), interest-cohort=()",
  "cross-origin-opener-policy": "same-origin",
};

function contentType(path) {
  if (path.endsWith(".md")) return "text/markdown; charset=utf-8";
  if (path.endsWith(".txt") || path.endsWith(".sh")) return "text/plain; charset=utf-8";
  if (path.endsWith(".xml")) return "application/xml; charset=utf-8";
  if (path.endsWith(".wasm")) return "application/wasm";
  if (path.startsWith("/casts/")) return "application/x-asciicast; charset=utf-8";
  return "";
}

export default {
  async fetch(request, env) {
    const url = new URL(request.url);
    if (request.method !== "GET" && request.method !== "HEAD") {
      return new Response("method not allowed", { status: 405, headers: { allow: "GET, HEAD" } });
    }
    let path = url.pathname;
    const wantsMarkdown = (request.headers.get("accept") || "").includes("text/markdown");
    if (wantsMarkdown && MARKDOWN[path]) path = MARKDOWN[path];
    if (ASSETS.has(path) || MEDIA.test(path)) {
      const req = path === url.pathname ? request : new Request(new URL(path, url.origin), request);
      const res = await env.ASSETS.fetch(req); // /pricing serves pricing.html; .html and trailing-slash forms redirect to it
      const out = new Response(res.body, res);
      for (const [k, v] of Object.entries(SECURITY_HEADERS)) out.headers.set(k, v);
      const type = contentType(path);
      if (type) out.headers.set("content-type", type);
      if (MARKDOWN[url.pathname]) {
        out.headers.set("link", LINK);
        out.headers.set("vary", "accept");
      }
      if (path.startsWith("/fonts/")) out.headers.set("cache-control", "public, max-age=31536000, immutable");
      return out;
    }
    if (path === "/docs" || path.startsWith("/docs/")) return Response.redirect(DOCS_CDLOCK, 302);
    return Response.redirect(DOCS_HOME, 302);
  },
};
