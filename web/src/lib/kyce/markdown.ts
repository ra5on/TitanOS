// 1.94: Kyce's answers as safe HTML. markdown-it reads CommonMark with
// tables; HTML in the answer stays text (`html: false`); links only go to
// http(s), mailto and the pages of TitanOS, and open outside the page.
// Code is coloured by lib/code-highlight.ts and wraps (no scroll bar).
import MarkdownIt from 'markdown-it';
import { highlight } from '../code-highlight.ts';

const md = new MarkdownIt({ html: false, linkify: true, breaks: true, typographer: false });

const SAFE_LINK = /^(https?:\/\/|mailto:|\/(?!\/))/i;
md.validateLink = (url: string) => SAFE_LINK.test(url.trim());

function escape(text: string): string {
	return text.replace(
		/[&<>"']/g,
		(c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' })[c]!,
	);
}

md.renderer.rules.fence = (tokens, idx) => {
	const token = tokens[idx];
	const lang = token.info.trim().split(/\s+/)[0] ?? '';
	let body: string;
	try {
		body = lang ? highlight(token.content, lang) : escape(token.content);
	} catch {
		body = escape(token.content);
	}
	return `<pre class="k-code"><code>${body}</code></pre>\n`;
};
md.renderer.rules.code_block = (tokens, idx) =>
	`<pre class="k-code"><code>${escape(tokens[idx].content)}</code></pre>\n`;

const linkOpen =
	md.renderer.rules.link_open ??
	((tokens, idx, options, _env, self) => self.renderToken(tokens, idx, options));
md.renderer.rules.link_open = (tokens, idx, options, env, self) => {
	const token = tokens[idx];
	const href = token.attrGet('href') ?? '';
	if (/^(https?:|mailto:)/i.test(href)) {
		token.attrSet('target', '_blank');
		token.attrSet('rel', 'noopener noreferrer');
	}
	return linkOpen(tokens, idx, options, env, self);
};

// A picture is loaded as soon as the answer shows, and its address tells the
// other side what stands in it; text from outside could make Kyce put what it
// read there. It stays a link with its name (as in lib/notes/markdown.ts).
md.renderer.rules.image = (tokens, idx, options, env, self) => {
	const token = tokens[idx];
	const src = token.attrGet('src') ?? '';
	const alt = self.renderInlineAsText(token.children ?? [], options, env);
	return `<a href="${escape(src)}" target="_blank" rel="noopener noreferrer">${escape(alt || src)}</a>`;
};

/** The answer as HTML ('' for no text). */
export function renderAnswer(text: string | undefined | null): string {
	if (!text) return '';
	return md.render(text);
}
