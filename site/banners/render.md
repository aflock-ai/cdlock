# Social cards

`banner.html` draws the Open Graph and Twitter cards for cdlock.dev, and the
GitHub repository's social preview, in the site's dark theme. The terminal
lines are real `cdlock check` output (README, `examples/aws-ecs/github.yml`).

To re-render, serve `site/` and screenshot each variant at its exact size in
Chrome (devtools device emulation, scale 1):

    python3 -m http.server 8782 --directory site

| Variant | URL | Size | Output |
| --- | --- | --- | --- |
| home | `/banners/banner.html?v=home` | 1200x630 | `public/og/home.png` |
| pricing | `/banners/banner.html?v=pricing` | 1200x630 | `public/og/pricing.png` |
| start | `/banners/banner.html?v=start` | 1200x630 | `public/og/start.png` |
| github | `/banners/banner.html?v=github` | 1280x640 | `public/og/github.png` |

Use a distinct query string per render (`?v=`); changing only the URL hash
does not reload the page.

The pages point at the cards with `og:image` and `twitter:image`. GitHub's
social preview has no API: upload `public/og/github.png` in the repository's
Settings, under Social preview.
