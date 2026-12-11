// cdlock.dev: the explainer page and /pricing. /docs and every other path forward to the
// TestifySec docs. No cookies, no analytics, no third-party requests.
const DOCS_HOME = "https://www.testifysec.com/docs/";
const DOCS_CDLOCK = "https://www.testifysec.com/docs/cdlock/";

const ASSETS = new Set(["/", "/index.html", "/pricing", "/pricing/", "/pricing.html", "/style.css", "/app.js", "/favicon.svg",
  "/fonts/dm-sans-latin-wght-normal.woff2", "/fonts/dm-mono-latin-400-normal.woff2", "/fonts/dm-mono-latin-500-normal.woff2",
  // The recordings the example films are drawn from (site/walkthrough/casts).
  ...["kubernetes", "helm", "aws-ecs", "aws-lambda", "aws-s3-static-site", "gcp-cloud-run", "azure-container-apps",
    "cloudflare-workers", "terraform", "vm-systemd"].map((t) => `/casts/${t}.cast`)]);

const SECURITY_HEADERS = {
  "content-security-policy":
    "default-src 'none'; script-src 'self'; style-src 'self'; font-src 'self'; img-src 'self' data:; connect-src 'none'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'",
  "strict-transport-security": "max-age=63072000; includeSubDomains; preload",
  "x-content-type-options": "nosniff",
  "referrer-policy": "strict-origin-when-cross-origin",
  "permissions-policy": "camera=(), microphone=(), geolocation=(), interest-cohort=()",
  "cross-origin-opener-policy": "same-origin",
};

export default {
  async fetch(request, env) {
    const url = new URL(request.url);
    if (request.method !== "GET" && request.method !== "HEAD") {
      return new Response("method not allowed", { status: 405, headers: { allow: "GET, HEAD" } });
    }
    if (ASSETS.has(url.pathname)) {
      const res = await env.ASSETS.fetch(request); // /pricing serves pricing.html; .html and trailing-slash forms redirect to it
      const out = new Response(res.body, res);
      for (const [k, v] of Object.entries(SECURITY_HEADERS)) out.headers.set(k, v);
      if (url.pathname.startsWith("/fonts/")) out.headers.set("cache-control", "public, max-age=31536000, immutable");
      if (url.pathname.startsWith("/casts/")) out.headers.set("content-type", "application/x-asciicast; charset=utf-8");
      return out;
    }
    if (url.pathname === "/docs" || url.pathname.startsWith("/docs/")) return Response.redirect(DOCS_CDLOCK, 302);
    return Response.redirect(DOCS_HOME, 302);
  },
};
