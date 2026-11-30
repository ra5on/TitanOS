// 1.56 (PLAN §140): a note as safe HTML. markdown-it reads CommonMark and
// tables; HTML in the note stays text (`html: false`); links only go to
// http(s), mailto, the pages of TitanOS and the note's own attachments
// (`att:<id>`). Code blocks are coloured by lib/code-highlight.ts – with
// the language named in the fence, or the one recognised from the code –
// and scroll sideways in their own frame. "- [ ]" and "- [x]" become
// checkboxes that know the line of the note they stand for (markdown-it's
// token.map), so a click ticks exactly that line, also after a code block
// with "[ ]" in it.
import MarkdownIt from 'markdown-it';
import type Token from 'markdown-it/lib/token.mjs';
import { highlight } from '../code-highlight.ts';
import { attachmentURL } from './api.ts';

type Env = {
	note: string;
	readOnly: boolean;
	labels: { open: string; done: string; code: string };
};

const md = new MarkdownIt({ html: false, linkify: true, breaks: true, typographer: false });

const SAFE_LINK = /^(https?:\/\/|mailto:|att:[0-9a-f]{16}$|\/(?!\/))/i;
md.validateLink = (url: string) => SAFE_LINK.test(url.trim());

function escape(text: string): string {
	return text.replace(
		/[&<>"']/g,
		(c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' })[c]!,
	);
}

/** The language of a piece of code without a name in its fence ('' = plain). */
export function guessLanguage(code: string): string {
	const c = code.trim();
	if (!c) return '';
	if (/^[[{]/.test(c)) {
		try {
			JSON.parse(c);
			return 'json';
		} catch {
			// not JSON
		}
	}
	if (/^#!.*\b(ba|z)?sh\b/.test(c) || /^\s*\$ \S/m.test(c)) return 'shell';
	if (/^package \w+/m.test(c) && /\bfunc\b/.test(c)) return 'go';
	if (/^\s*func \w+\(/m.test(c) && /:=/.test(c)) return 'go';
	if (/^\s*(def|class) \w+.*:\s*$/m.test(c) || /^\s*(from \w+ )?import \w+\s*$/m.test(c))
		return 'python';
	if (/^\s*(SELECT|INSERT INTO|UPDATE|DELETE FROM|CREATE TABLE)\b/im.test(c)) return 'sql';
	if (/^FROM \S+/m.test(c) && /^(RUN|CMD|COPY|ENTRYPOINT) /m.test(c)) return 'dockerfile';
	if (/\b(const|let|function|=>|import .* from|export )\b/.test(c)) return 'javascript';
	if (/^\s*\[[\w.-]+\]\s*$/m.test(c) && /^\s*[\w.-]+\s*=/m.test(c)) return 'ini';
	if (/^\s*(sudo|apt|docker|systemctl|cd|ls|cat|grep|curl|git|npm|mkdir)\b/m.test(c))
		return 'shell';
	if (
		/^\s*[\w.-]+:\s/m.test(c) &&
		c.split('\n').filter((l) => /^\s*[\w.-]+:(\s|$)/.test(l)).length >= 2
	)
		return 'yaml';
	return '';
}

/** The names shown above a code block (proper names, the same in every language). */
const LANG_NAMES: Record<string, string> = {
	json: 'JSON',
	shell: 'Shell',
	bash: 'Bash',
	sh: 'Shell',
	go: 'Go',
	python: 'Python',
	py: 'Python',
	sql: 'SQL',
	dockerfile: 'Dockerfile',
	javascript: 'JavaScript',
	js: 'JavaScript',
	ts: 'TypeScript',
	typescript: 'TypeScript',
	ini: 'INI',
	toml: 'TOML',
	yaml: 'YAML',
	yml: 'YAML',
};

md.renderer.rules.fence = (tokens, idx, _options, env: Env) => {
	const token = tokens[idx];
	const named = token.info.trim().split(/\s+/)[0] ?? '';
	const lang = named || guessLanguage(token.content);
	const label = LANG_NAMES[lang.toLowerCase()] ?? (lang ? lang : '');
	const tag = label
		? `<span class="n-lang">${escape(named ? label : `${label} · ${env.labels.code}`)}</span>`
		: '';
	return `<div class="n-code" data-lang="${escape(lang)}">${tag}<pre tabindex="0"><code>${highlight(token.content, lang)}</code></pre></div>\n`;
};
md.renderer.rules.code_block = md.renderer.rules.fence;

// A table scrolls sideways inside its own frame instead of widening the note.
md.renderer.rules.table_open = () => '<div class="n-table"><table>';
md.renderer.rules.table_close = () => '</table></div>';

function attachmentHref(env: Env, url: string, download: boolean): string {
	const m = /^att:([0-9a-f]{16})$/i.exec(url.trim());
	return m ? attachmentURL(env.note, m[1], download) : url;
}

const defaultLink =
	md.renderer.rules.link_open ??
	((tokens, idx, options, _env, self) => self.renderToken(tokens, idx, options));
md.renderer.rules.link_open = (tokens, idx, options, env: Env, self) => {
	const token = tokens[idx];
	const href = token.attrGet('href') ?? '';
	if (/^att:/i.test(href)) token.attrSet('href', attachmentHref(env, href, true));
	else if (/^https?:/i.test(href)) {
		token.attrSet('target', '_blank');
		token.attrSet('rel', 'noopener noreferrer');
	}
	return defaultLink(tokens, idx, options, env, self);
};
const defaultImage = md.renderer.rules.image!;
md.renderer.rules.image = (tokens, idx, options, env: Env, self) => {
	const token = tokens[idx];
	const src = token.attrGet('src') ?? '';
	if (/^att:/i.test(src)) token.attrSet('src', attachmentHref(env, src, false));
	else {
		// Only the note's own attachments are loaded: a picture of another
		// host, or any other address of TitanOS (a shared note must not make
		// the reader's browser ask for pages just by being shown), stays a
		// link with its name.
		const alt = self.renderInlineAsText(token.children ?? [], options, env);
		return `<a href="${escape(src)}" target="_blank" rel="noopener noreferrer">${escape(alt || src)}</a>`;
	}
	token.attrSet('loading', 'lazy');
	return defaultImage(tokens, idx, options, env, self);
};

// Checklists: "[ ] " or "[x] " at the start of a list item's first line.
md.core.ruler.after('inline', 'note-tasks', (state) => {
	const tokens = state.tokens;
	for (let i = 2; i < tokens.length; i++) {
		const inline = tokens[i];
		if (
			inline.type !== 'inline' ||
			tokens[i - 1].type !== 'paragraph_open' ||
			tokens[i - 2].type !== 'list_item_open'
		)
			continue;
		const first = inline.children?.[0];
		const m = first?.type === 'text' ? /^\[( |x|X)\]\s+/.exec(first.content) : null;
		const line = tokens[i - 2].map?.[0];
		if (!first || !m || line === undefined) continue;
		const done = m[1] !== ' ';
		first.content = first.content.slice(m[0].length);
		const box = new state.Token('html_inline', '', 0) as Token;
		const env = state.env as Env;
		box.content = `<input type="checkbox" class="n-check" data-line="${line}"${done ? ' checked' : ''}${env.readOnly ? ' disabled' : ''} aria-label="${escape(done ? env.labels.done : env.labels.open)}" />`;
		inline.children!.unshift(box);
		tokens[i - 2].attrJoin('class', done ? 'n-task done' : 'n-task');
	}
});

/** The note as HTML; `note` is the viewer's id (for its attachments). */
export function noteHtml(
	text: string,
	note: string,
	readOnly: boolean,
	labels: Env['labels'],
): string {
	return md.render(text ?? '', { note, readOnly, labels } satisfies Env);
}
