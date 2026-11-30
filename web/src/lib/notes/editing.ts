// 1.58 (PLAN §146, owner 30.11.2026): helpers of the editor of Notizen –
// code pasted gets its fence by itself, ``` + Enter closes its block, and
// the context menu wraps a selection. Pure functions on text and caret, so
// the tests run without a browser.
import { guessLanguage } from './markdown.ts';

/** An edit: the new text and where the caret (or selection) goes. */
export type Edit = { text: string; start: number; end: number };

const FENCE = /^\s*(```|~~~)/;

/** Whether pos lies inside a fenced code block (an odd number of fences above it). */
export function insideFence(text: string, pos: number): boolean {
	let open = false;
	for (const line of text.slice(0, pos).split('\n').slice(0, -1)) {
		if (FENCE.test(line)) open = !open;
	}
	return open;
}

/**
 * Pasted text that is code: JSON, or several lines of a language the notes
 * know (YAML, shell, Go, Python, SQL, Dockerfile, JavaScript, INI). Prose
 * with one "Name: Wert" line, a list or a single sentence is not code.
 */
export function looksLikeCode(pasted: string): string {
	const c = pasted.replace(/\r\n?/g, '\n').trim();
	if (!c || c.includes('```') || c.length > 200_000) return '';
	const lines = c.split('\n').filter((l) => l.trim());
	const lang = guessLanguage(c);
	if (lang === 'json') return /^[[{]/.test(c) && (lines.length > 1 || c.length > 20) ? lang : '';
	if (!lang || lines.length < 2) return '';
	if (lang === 'yaml') {
		// YAML only with nesting or a list under a key ("trigger:\n  - …"),
		// or many key lines: "Datum: …\nOrt: …" stays a note.
		const keys = lines.filter((l) => /^\s*-?\s*[\w.-]+:(\s|$)/.test(l)).length;
		const nested = lines.some((l) => /^\s{2,}\S/.test(l));
		if (!(nested && keys >= 2) && keys < 5) return '';
	}
	if (lang === 'javascript' && !/[;{}()=]/.test(c)) return '';
	return lang;
}

/** Text pasted at start..end, fenced as code when it is code and not inside a block already. */
export function pasteEdit(
	text: string,
	start: number,
	end: number,
	pasted: string,
): (Edit & { lang: string }) | null {
	const lang = looksLikeCode(pasted);
	if (!lang || insideFence(text, start)) return null;
	const before = text.slice(0, start);
	const after = text.slice(end);
	const lead = before && !before.endsWith('\n') ? '\n' : '';
	const tail = after.startsWith('\n') ? '' : '\n';
	const block = '```' + lang + '\n' + pasted.replace(/\r\n?/g, '\n').replace(/\n+$/, '') + '\n```';
	const next = before + lead + block + tail + after;
	const caret = before.length + lead.length + block.length + tail.length;
	return { text: next, start: caret, end: caret, lang };
}

/**
 * Enter at the end of a line that opens a block ("```" or "```yaml"): the
 * closing fence goes below and the caret on the empty line between.
 */
export function enterEdit(text: string, pos: number): Edit | null {
	const lineStart = text.lastIndexOf('\n', pos - 1) + 1;
	const lineEnd = text.indexOf('\n', pos);
	const rest = lineEnd < 0 ? text.slice(pos) : text.slice(pos, lineEnd);
	if (rest.trim()) return null;
	const line = text.slice(lineStart, pos);
	const m = /^(\s*)(```|~~~)[\w+-]*\s*$/.exec(line);
	if (!m || insideFence(text, lineStart)) return null;
	// A fence that already has its end further down is left alone.
	let open = true;
	for (const l of text.slice(pos).split('\n').slice(1)) {
		if (FENCE.test(l)) {
			open = false;
			break;
		}
	}
	if (!open) return null;
	const insert = '\n' + m[1] + '\n' + m[1] + m[2];
	const next = text.slice(0, pos) + insert + text.slice(pos);
	const caret = pos + 1 + m[1].length;
	return { text: next, start: caret, end: caret };
}

/** The selection as a code block (or an empty block at the caret). */
export function codeEdit(text: string, start: number, end: number): Edit {
	const sel = text.slice(start, end);
	const before = text.slice(0, start);
	const lead = before && !before.endsWith('\n') ? '\n' : '';
	const lang = sel ? guessLanguage(sel) : '';
	const body = sel.replace(/\n+$/, '');
	const block = '```' + lang + '\n' + body + '\n```\n';
	const next = before + lead + block + text.slice(end).replace(/^\n/, '');
	const inner = before.length + lead.length + 3 + lang.length + 1;
	return sel
		? { text: next, start: inner, end: inner + body.length }
		: { text: next, start: inner, end: inner };
}

/** A prefix at the start of each selected line ("- [ ] ", "# "); again it is taken away. */
export function lineEdit(text: string, start: number, end: number, prefix: string): Edit {
	const from = text.lastIndexOf('\n', start - 1) + 1;
	let to = text.indexOf('\n', Math.max(end - (end > start ? 1 : 0), start));
	if (to < 0) to = text.length;
	const lines = text.slice(from, to).split('\n');
	const has = lines.every((l) => l.startsWith(prefix));
	const done = lines.map((l) => (has ? l.slice(prefix.length) : prefix + l)).join('\n');
	const next = text.slice(0, from) + done + text.slice(to);
	const shift = has ? -prefix.length : prefix.length;
	return {
		text: next,
		start: Math.max(from, start + shift),
		end: from + done.length - (text.slice(from, to).length - (end - from)),
	};
}

/** The selection between two marks ("**" for bold); around a mark already there it is taken away. */
export function wrapEdit(text: string, start: number, end: number, mark: string): Edit {
	const sel = text.slice(start, end);
	if (
		text.slice(start - mark.length, start) === mark &&
		text.slice(end, end + mark.length) === mark
	) {
		const next = text.slice(0, start - mark.length) + sel + text.slice(end + mark.length);
		return { text: next, start: start - mark.length, end: end - mark.length };
	}
	const next = text.slice(0, start) + mark + sel + mark + text.slice(end);
	return { text: next, start: start + mark.length, end: end + mark.length };
}
