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
import { asFence, parseBlock, type BlockRange } from './blocks.ts';
import type Token from 'markdown-it/lib/token.mjs';
import { highlight } from '../code-highlight.ts';
import { attachmentURL } from './api.ts';

import type { Structure } from './document.ts';
type Env = {
	blocks?: BlockRange[];
	counts?: { total: number; done: number };
	note: string;
	readOnly: boolean;
	labels: { open: string; done: string; code: string; empty?: string; actions?: string };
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
	if (
		named === 'titanos-note' &&
		token.type === 'fence' &&
		token.level === 0 &&
		token.map &&
		env.blocks
	) {
		const block = parseBlock(token.content);
		if (block) {
			const [from, to] = token.map;
			env.blocks.push({ from, to, block });
			return '<!--titanos-note-block-->';
		}
	}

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
		const m = first?.type === 'text' ? /^\[( |x|X)\](?:\s+|$)/.exec(first.content) : null;
		const line = tokens[i - 2].map?.[0];
		if (!first || !m || line === undefined) continue;
		const done = m[1] !== ' ';
		first.content = first.content.slice(m[0].length);
		const box = new state.Token('html_inline', '', 0) as Token;
		const env = state.env as Env;
		if (env.counts) {
			env.counts.total++;
			if (done) env.counts.done++;
		}
		const title = inline.content.slice(m[0].length).split('\n')[0].trim();
		const name = [title || env.labels.empty, done ? env.labels.done : env.labels.open]
			.filter(Boolean)
			.join(', ');
		const item = tokens[i - 2];
		item.attrSet('data-object', 'task');
		item.attrSet('data-start', String(line));
		item.attrSet('data-end', String(item.map![1]));
		box.content = `<input type="checkbox" class="n-check" data-line="${line}"${done ? ' checked' : ''}${env.readOnly ? ' disabled' : ''} aria-label="${escape(name)}" />`;
		inline.children!.unshift(box);
		if (!title && !env.readOnly && env.labels.empty) {
			const hint = new state.Token('text', '', 0);
			hint.content = env.labels.empty;
			inline.children!.push(hint);
		}
		const startLabel = new state.Token('html_inline', '', 0);
		startLabel.content = '<span class="task-label">';
		inline.children!.splice(1, 0, startLabel);
		const endLabel = new state.Token('html_inline', '', 0);
		endLabel.content = '</span>';
		inline.children!.push(endLabel);
		if (!env.readOnly && env.labels.actions) {
			const more = new state.Token('html_inline', '', 0);
			more.content = `<button type="button" class="task-more" aria-haspopup="menu" aria-label="${escape(env.labels.actions + (title ? ': ' + title : ''))}">⋯</button>`;
			inline.children!.push(more);
		}
		tokens[i - 2].attrJoin('class', done ? 'n-task done' : 'n-task');
	}
});

// 1.60 (PLAN §147): [[Titel]] links to another note, #tag filters by a
// tag, headings get an id for the table of contents.
md.inline.ruler.before('link', 'note-wiki', (state, silent) => {
	const src = state.src.slice(state.pos);
	const m = /^\[\[([^[\]|\n]{1,200})(?:\|([^[\]\n]{0,200}))?\]\]/.exec(src);
	if (!m) return false;
	if (!silent) {
		const token = state.push('html_inline', '', 0);
		const title = m[1].trim();
		token.content = `<a href="#" class="n-wiki" data-wiki="${escape(title)}">${escape((m[2] ?? '').trim() || title)}</a>`;
	}
	state.pos += m[0].length;
	return true;
});
md.inline.ruler.before('link', 'note-typography', (state, silent) => {
	const at = state.pos,
		max = state.posMax;
	if (state.src[at] !== '[' || state.src.indexOf(']{tn:', at + 1) < 0) return false;
	const end = state.md.helpers.parseLinkLabel(state, at, false);
	if (end < 0) return false;
	const m = /^\{tn:(system|serif|mono):(14|16|18|20|24|32)\}/.exec(state.src.slice(end + 1, max));
	if (!m) return false;
	if (!silent) {
		state.pos = at + 1;
		state.posMax = end;
		const open = state.push('span_open', 'span', 1);
		open.attrSet('class', 'n-font-' + m[1]);
		open.attrSet('style', 'font-size:' + m[2] + 'px');
		state.md.inline.tokenize(state);
		state.push('span_close', 'span', -1);
		state.posMax = max;
	}
	state.pos = end + 1 + m[0].length;
	return true;
});
md.inline.ruler.before('text', 'note-tag', (state, silent) => {
	if (state.src.charCodeAt(state.pos) !== 0x23 /* # */) return false;
	const prev = state.pos > 0 ? state.src[state.pos - 1] : ' ';
	if (!/[\s(\[,;]/.test(prev)) return false;
	const m = /^#([\p{L}\p{N}][\p{L}\p{N}_/-]{0,39})/u.exec(state.src.slice(state.pos));
	if (!m || !/\p{L}/u.test(m[1])) return false;
	const tag = m[1].replace(/[/_-]+$/, '').toLowerCase();
	if (!silent) {
		const token = state.push('html_inline', '', 0);
		token.content = `<a href="#" class="n-tag" data-tag="${escape(tag)}">#${escape(m[1])}</a>`;
	}
	state.pos += m[0].length;
	return true;
});
// 1.61 (PLAN §147): a link that stands alone in its paragraph becomes a
// card (NotesApp fills it from /notes/preview, read by the NAS).
md.core.ruler.push('note-link-cards', (state) => {
	const tokens = state.tokens;
	for (let i = 1; i < tokens.length - 1; i++) {
		const inline = tokens[i];
		if (inline.type !== 'inline' || tokens[i - 1].type !== 'paragraph_open') continue;
		const kids = (inline.children ?? []).filter(
			(k) => !(k.type === 'text' && !k.content.trim()) && k.type !== 'softbreak',
		);
		if (kids.length !== 3 || kids[0].type !== 'link_open' || kids[2].type !== 'link_close')
			continue;
		const href = kids[0].attrGet('href') ?? '';
		if (/^https?:\/\//i.test(href)) kids[0].attrSet('data-card', '1');
	}
});
md.core.ruler.push('note-heading-ids', (state) => {
	let n = 0;
	for (const token of state.tokens)
		if (token.type === 'heading_open') token.attrSet('id', `n-h-${n++}`);
});

/** The headings of a note for its table of contents (level, text, id as in noteHtml). */
export function headingsOf(text: string): { level: number; text: string; id: string }[] {
	const tokens = md.parse(text ?? '', {
		note: '',
		readOnly: true,
		labels: { open: '', done: '', code: '' },
	} satisfies Env);
	const out: { level: number; text: string; id: string }[] = [];
	let n = 0;
	for (let i = 0; i < tokens.length; i++) {
		if (tokens[i].type !== 'heading_open') continue;
		const inline = tokens[i + 1];
		out.push({
			level: Number(tokens[i].tag.slice(1)),
			text: (inline?.content ?? '').replace(
				/\[\[([^\]|]+)(?:\|([^\]]*))?\]\]/g,
				(_, a, b) => b || a,
			),
			id: `n-h-${n++}`,
		});
	}
	return out;
}

/** The note as HTML; `note` is the viewer's id (for its attachments). */
export const rich = (text: string) => /[#*_~\x60\[]|https?:\/\//.test(text);
export function inlineNote(text: string, note: string): string {
	return md.renderInline(text, {
		note,
		readOnly: true,
		labels: { open: '', done: '', code: '' },
	} satisfies Env);
}

export function noteHtml(
	text: string,
	note: string,
	readOnly: boolean,
	labels: Env['labels'],
): string {
	return renderedNote(text, note, readOnly, labels).html;
}

export function renderedNote(
	text: string,
	note: string,
	readOnly: boolean,
	labels: Env['labels'],
	structured = false,
) {
	const counts = { total: 0, done: 0 };
	const blocks: BlockRange[] = [];
	const env: Env = { note, readOnly, labels, counts, blocks: structured ? blocks : undefined };
	const tokens = md.parse(text ?? '', env);
	const objects: Structure[] = [];
	if (structured)
		for (const token of tokens) {
			if (!token.map) continue;
			const [from, to] = token.map;
			if (token.type === 'table_open' && token.level === 0)
				objects.push({ kind: 'table', from, to });
			if (token.type === 'list_item_open' && token.attrGet('data-object') === 'task')
				objects.push({ kind: 'task', from, to: from + 1, itemEnd: to });
		}
	const html = md.renderer.render(tokens, md.options, env);
	const headingLines = tokens
		.filter((t) => t.type === 'heading_open' && t.map)
		.map((t) => t.map![0]);
	return { html, blocks, objects, headingLines, ...counts };
}

export function openTasksIn(text: string): { line: number; title: string; raw: string }[] {
	const tokens = md.parse(text, {
		note: '',
		readOnly: true,
		labels: { open: '', done: '', code: '' },
	} satisfies Env);
	const lines = text.split('\n');
	const tasks: { line: number; title: string; raw: string }[] = [];
	for (let i = 0; i < tokens.length - 2; i++) {
		const item = tokens[i],
			inline = tokens[i + 2];
		if (
			item.type !== 'list_item_open' ||
			!item.map ||
			item.attrGet('data-object') !== 'task' ||
			inline.type !== 'inline' ||
			!/^\[ \](?:\s|$)/.test(inline.content)
		)
			continue;
		const line = item.map[0];
		tasks.push({ line, raw: lines[line], title: inline.content.slice(3).trim().split('\n')[0] });
	}
	return tasks;
}

/** Attachments get new IDs when a note is locked or permanently unlocked. */
export function remapNoteAttachment(text: string, before: string, after: string): string {
	const links = text.replaceAll(`(att:${before})`, `(att:${after})`);
	if (!links.includes('titanos-note')) return links;
	const { blocks } = renderedNote(links, '', true, { open: '', done: '', code: '' }, true);
	const lines = links.split('\n');
	for (const { block, from, to } of blocks.reverse()) {
		if (block.kind === 'pdf' && block.attachment === before)
			lines.splice(from, to - from, asFence({ ...block, attachment: after }));
	}
	return lines.join('\n');
}
