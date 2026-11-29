#!/usr/bin/env node
// Builds docs/nodespot-manual.pdf from docs/MANUAL.md.
//
//   node scripts/manual-pdf.mjs          (or: make manual)
//
// MANUAL.md is turned into HTML by the small dependency-free converter below (it handles only what the manual uses:
// headings, paragraphs, nested lists, tables, code blocks, block quotes, rules, and inline code, bold, italic, links
// and images), then printed with Playwright Chromium (require('playwright') must resolve): Letter size, a page
// break before each main section, and a footer "nodespot <version> manual" with page numbers. The version is read from
// the line "For nodespot X.Y.Z" in MANUAL.md. Images are resolved relative to docs/.
// When the UI changes, rerun "make manual" (it retakes the screenshots first, then rebuilds the PDF).
import { createRequire } from 'node:module';
import { mkdtempSync, readFileSync, rmSync, statSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { dirname, join, resolve } from 'node:path';
import { fileURLToPath, pathToFileURL } from 'node:url';

const require = createRequire(import.meta.url);
let chromium;
try { ({ chromium } = require('playwright')); } catch { console.error('Playwright is not available (require("playwright") failed).'); process.exit(1); }

const root = resolve(dirname(fileURLToPath(import.meta.url)), '..');
const docs = join(root, 'docs');
const src = readFileSync(join(docs, 'MANUAL.md'), 'utf8');
const version = (src.match(/^For nodespot (\S+)\s*$/m) || [])[1];
if (!version) { console.error('MANUAL.md has no "For nodespot X.Y.Z" line.'); process.exit(1); }

const esc = (s) => s.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;');
const slug = (s) => s.toLowerCase().replace(/<[^>]+>/g, '').replace(/[^a-z0-9 -]/g, '').trim().replace(/ /g, '-');

// ---- inline
function inline(s) {
  const codes = [];
  s = s.replace(/`([^`]+)`/g, (_, c) => { codes.push(c); return `\u0000${codes.length - 1}\u0000`; });
  s = esc(s);
  s = s.replace(/!\[([^\]]*)\]\(([^)]+)\)/g, (_, alt, u) => `<img src="${u}" alt="${alt}" class="${/imager-/.test(u) ? 'imager' : 'shot'}">`);
  s = s.replace(/\[([^\]]+)\]\(([^)]+)\)/g, (_, t, u) => `<a href="${u}">${t}</a>`);
  s = s.replace(/&lt;(https?:\/\/[^&\s]+)&gt;/g, '<a href="$1">$1</a>');
  s = s.replace(/\*\*([^*]+)\*\*/g, '<strong>$1</strong>');
  s = s.replace(/(^|[^*\w])\*([^*]+)\*(?![*\w])/g, '$1<em>$2</em>');
  return s.replace(/\u0000(\d+)\u0000/g, (_, i) => `<code>${esc(codes[+i])}</code>`);
}

// ---- blocks
const itemRe = /^(\s*)(\d+\.|[-*])\s+(.*)$/;
function blocks(lines) {
  let html = '';
  let i = 0;
  while (i < lines.length) {
    const line = lines[i];
    if (!line.trim()) { i++; continue; }
    if (/^<!--/.test(line.trim())) { while (i < lines.length && !/-->/.test(lines[i])) i++; i++; continue; }
    let m;
    if (/^```/.test(line)) {
      const code = []; i++;
      while (i < lines.length && !/^```/.test(lines[i])) code.push(lines[i++]);
      i++;
      html += `<pre><code>${esc(code.join('\n'))}</code></pre>\n`; continue;
    }
    if ((m = line.match(/^(#{1,4})\s+(.*)$/))) {
      const n = m[1].length, t = m[2];
      html += `<h${n} id="${slug(t.replace(/[*`]/g, ''))}">${inline(t)}</h${n}>\n`; i++; continue;
    }
    if (/^---+\s*$/.test(line)) { html += '<hr>\n'; i++; continue; }
    if (/^>/.test(line)) {
      const q = [];
      while (i < lines.length && /^>/.test(lines[i])) q.push(lines[i++].replace(/^>\s?/, ''));
      html += `<blockquote>${blocks(q)}</blockquote>\n`; continue;
    }
    if (/^\|/.test(line) && /^\|[\s:|-]+\|\s*$/.test(lines[i + 1] || '')) {
      const rows = [];
      while (i < lines.length && /^\|/.test(lines[i])) rows.push(lines[i++]);
      const cells = (r) => r.replace(/^\||\|\s*$/g, '').split('|').map((c) => c.trim());
      html += '<table><thead><tr>' + cells(rows[0]).map((c) => `<th>${inline(c)}</th>`).join('') + '</tr></thead><tbody>' +
        rows.slice(2).map((r) => '<tr>' + cells(r).map((c) => `<td>${inline(c)}</td>`).join('') + '</tr>').join('') + '</tbody></table>\n';
      continue;
    }
    if ((m = line.match(itemRe))) {
      const ordered = /\d/.test(m[2]);
      const base = m[1].length;
      const items = [];
      while (i < lines.length) {
        const mm = lines[i].match(itemRe);
        if (mm && mm[1].length === base) {
          const width = mm[1].length + mm[2].length + 1;
          const cur = { n: ordered ? parseInt(mm[2], 10) : 0, lines: [mm[3]] };
          items.push(cur); i++;
          while (i < lines.length) {
            const l = lines[i];
            if (!l.trim()) {
              // a blank line stays in the item only if an indented line follows
              let j = i; while (j < lines.length && !lines[j].trim()) j++;
              if (j < lines.length && /^\s/.test(lines[j]) && lines[j].search(/\S/) > base) { cur.lines.push(''); i++; continue; }
              break;
            }
            if (l.search(/\S/) > base) { cur.lines.push(l.slice(Math.min(width, l.search(/\S/)))); i++; continue; }
            break;
          }
        } else break;
        while (i < lines.length && !lines[i].trim() && lines[i + 1] !== undefined && itemRe.test(lines[i + 1]) && lines[i + 1].match(itemRe)[1].length === base) i++;
      }
      const tag = ordered ? 'ol' : 'ul';
      html += `<${tag}${ordered && items[0].n !== 1 ? ` start="${items[0].n}"` : ''}>` +
        items.map((it) => `<li>${tight(it.lines)}</li>`).join('') + `</${tag}>\n`;
      continue;
    }
    // paragraph
    const p = [];
    while (i < lines.length && lines[i].trim() && !/^(#{1,4}\s|```|>|---+\s*$)/.test(lines[i]) && !(p.length && itemRe.test(lines[i]))) p.push(lines[i++]);
    html += `<p>${inline(p.join(' '))}</p>\n`;
  }
  return html;
}
// A list item: a lone paragraph is not wrapped in <p>.
function tight(lines) {
  const h = blocks(lines);
  return h.replace(/^<p>([\s\S]*?)<\/p>\n/, '$1\n');
}

const titleLine = src.split('\n').find((l) => /^# /.test(l)) || '';
const body = blocks(src.split('\n'));

const css = `
@page { size: Letter; margin: 0.9in 0.85in 0.95in; }
* { box-sizing: border-box; }
body { font: 11pt/1.5 "Helvetica Neue", Helvetica, Arial, "Liberation Sans", sans-serif; color: #1f2937; margin: 0; }
h1 { font-size: 28pt; line-height: 1.15; margin: 1.2in 0 .15in; color: #0f172a; }
h1 + p { font-size: 14pt; color: #475569; margin: 0 0 .4in; }
h2 { font-size: 19pt; margin: 0 0 .18in; padding-bottom: 6px; border-bottom: 2px solid #cbd5e1; color: #0f172a; break-before: page; break-after: avoid; }
h2#contents { break-before: auto; border: 0; margin-top: .3in; }
h3 { font-size: 14pt; margin: .3in 0 .1in; color: #0f172a; break-after: avoid; }
h4 { font-size: 11.5pt; margin: .2in 0 .06in; break-after: avoid; }
p { margin: 0 0 .12in; orphans: 3; widows: 3; }
ul, ol { margin: 0 0 .14in; padding-left: .3in; }
li { margin: 0 0 .07in; }
li > ul, li > ol { margin-top: .07in; }
a { color: #1d4ed8; text-decoration: none; }
code { font: 9.5pt "DejaVu Sans Mono", Menlo, Consolas, monospace; background: #f1f5f9; padding: 1px 4px; border-radius: 3px; }
pre { background: #f1f5f9; border: 1px solid #e2e8f0; border-radius: 5px; padding: 8px 10px; margin: .08in 0 .14in; break-inside: avoid; white-space: pre-wrap; word-break: break-all; }
pre code { background: none; padding: 0; }
blockquote { margin: .1in 0 .16in; padding: 8px 12px; background: #eff6ff; border-left: 4px solid #3b82f6; border-radius: 3px; break-inside: avoid; }
blockquote p { margin: 0; }
table { border-collapse: collapse; margin: .08in 0 .16in; width: 100%; break-inside: avoid; }
th, td { border: 1px solid #cbd5e1; padding: 5px 8px; text-align: left; vertical-align: top; }
th { background: #f1f5f9; }
hr { border: 0; border-top: 1px solid #cbd5e1; margin: .3in 0 .1in; }
img { display: block; margin: .08in 0 .14in; border: 1px solid #cbd5e1; border-radius: 4px; break-inside: avoid; }
img.shot { max-width: 100%; max-height: 4.6in; width: auto; height: auto; }
img.imager { width: 75%; height: auto; }
li img.imager { width: 75%; }
h2#contents + ol { columns: 2; column-gap: .4in; list-style-position: inside; padding-left: 0; }
`;

const html = `<!doctype html><html lang="en"><head><meta charset="utf-8"><title>${esc(titleLine.replace(/^# /, ''))}</title>
<base href="${pathToFileURL(docs).href}/"><style>${css}</style></head><body>${body}</body></html>`;

const outPdf = join(docs, 'nodespot-manual.pdf');
const browser = await chromium.launch();
try {
  const page = await browser.newPage();
  // A file:// page, so the images next to the manual load (setContent pages cannot read local files).
  const tmp = mkdtempSync(join(tmpdir(), 'manual-'));
  writeFileSync(join(tmp, 'manual.html'), html);
  await page.goto(pathToFileURL(join(tmp, 'manual.html')).href, { waitUntil: 'load' });
  rmSync(tmp, { recursive: true, force: true });
  await page.evaluate(() => Promise.all([...document.images].map((im) => im.complete ? 0 : new Promise((r) => { im.onload = im.onerror = r; }))));
  const broken = await page.evaluate(() => [...document.images].filter((im) => !im.naturalWidth).map((im) => im.getAttribute('src')));
  if (broken.length) { console.error('Missing images: ' + broken.join(', ')); process.exitCode = 1; }
  await page.pdf({
    path: outPdf, format: 'Letter', printBackground: true, displayHeaderFooter: true,
    headerTemplate: '<span></span>',
    footerTemplate: `<div style="width:100%;font:8pt Helvetica,Arial,sans-serif;color:#64748b;padding:0 0.85in;display:flex;justify-content:space-between"><span>nodespot ${esc(version)} manual</span><span>Page <span class="pageNumber"></span> of <span class="totalPages"></span></span></div>`,
    margin: { top: '0.9in', bottom: '0.95in', left: '0.85in', right: '0.85in' },
  });
} finally { await browser.close(); }
console.log(`Wrote ${outPdf} (${(statSync(outPdf).size / 1024 / 1024).toFixed(2)} MB)`);
