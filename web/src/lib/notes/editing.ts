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

// 1.60 (PLAN §147): the table editor – the Markdown table at the caret as
// rows of cells and back; a new one at the caret when there is none.
export type Table = { start: number; end: number; rows: string[][] };

const isRow = (line: string) => /^\s*\|.*\|\s*$/.test(line);
const isRule = (line: string) => /^\s*\|(\s*:?-{1,}:?\s*\|)+\s*$/.test(line);

function cells(line: string): string[] {
	const inner = line.trim().replace(/^\|/, '').replace(/\|$/, '');
	const out: string[] = [];
	let cur = '';
	for (let i = 0; i < inner.length; i++) {
		if (inner[i] === '\\' && inner[i + 1] === '|') {
			cur += '|';
			i++;
		} else if (inner[i] === '|') {
			out.push(cur.trim());
			cur = '';
		} else cur += inner[i];
	}
	out.push(cur.trim());
	return out;
}

/** The table the caret stands in (its lines and cells), or null. */
export function tableAt(text: string, pos: number): Table | null {
	const lines = text.split('\n');
	let offset = 0;
	let at = 0;
	for (let i = 0; i < lines.length; i++) {
		if (pos <= offset + lines[i].length) {
			at = i;
			break;
		}
		offset += lines[i].length + 1;
		at = i;
	}
	if (!isRow(lines[at] ?? '')) return null;
	let first = at;
	while (first > 0 && isRow(lines[first - 1])) first--;
	let last = at;
	while (last + 1 < lines.length && isRow(lines[last + 1])) last++;
	const block = lines.slice(first, last + 1);
	if (block.length < 2 || !isRule(block[1])) return null;
	const start = lines.slice(0, first).join('\n').length + (first > 0 ? 1 : 0);
	const end = start + block.join('\n').length;
	const rows = block.filter((_, i) => i !== 1).map(cells);
	const width = Math.max(...rows.map((r) => r.length));
	return { start, end, rows: rows.map((r) => [...r, ...Array(width - r.length).fill('')]) };
}

/** Rows of cells as a Markdown table (the first row is the head). */
export function tableText(rows: string[][]): string {
	const width = Math.max(1, ...rows.map((r) => r.length));
	const clean = rows.map((r) =>
		Array.from({ length: width }, (_, i) =>
			(r[i] ?? '').replace(/\n/g, ' ').replace(/\|/g, '\\|').trim(),
		),
	);
	const sizes = Array.from({ length: width }, (_, i) =>
		Math.max(3, ...clean.map((r) => [...r[i]].length)),
	);
	const line = (r: string[]) =>
		'| ' + r.map((c, i) => c + ' '.repeat(sizes[i] - [...c].length)).join(' | ') + ' |';
	return [
		line(clean[0] ?? []),
		'| ' + sizes.map((n) => '-'.repeat(n)).join(' | ') + ' |',
		...clean.slice(1).map(line),
	].join('\n');
}

/** The table put back into the text (or a new one at pos). */
export function tableEdit(text: string, table: Table | null, pos: number, rows: string[][]): Edit {
	const body = tableText(rows);
	if (table) {
		const next = text.slice(0, table.start) + body + text.slice(table.end);
		return { text: next, start: table.start + body.length, end: table.start + body.length };
	}
	const before = text.slice(0, pos);
	const lead = before && !before.endsWith('\n\n') ? (before.endsWith('\n') ? '\n' : '\n\n') : '';
	const next = before + lead + body + '\n' + text.slice(pos);
	const caret = before.length + lead.length + body.length + 1;
	return { text: next, start: caret, end: caret };
}

/** Change the style of the selected paragraphs, keeping the selected words and indentation. */
export function paragraphEdit(text: string, start: number, end: number, prefix: string): Edit {
	const from = start === 0 ? 0 : text.lastIndexOf('\n', start - 1) + 1;
	const last = text.indexOf('\n', end > start ? end - 1 : start);
	const to = last < 0 ? text.length : last;
	const lines = text.slice(from, to).split('\n');
	const blocks = lines.map((line) => {
		const match = /^([ \t]*)(#{1,6} |>[ \t]?|[-*+] |\d+[.)] )?/.exec(line)!;
		return { indent: match[1].length, old: match[2] ?? '', line };
	});
	const plain = blocks.every(
		(b) => b.old === prefix || (prefix === '1. ' && /^\d+[.)] $/.test(b.old)),
	);
	let at = from;
	let movedStart = start,
		movedEnd = end;
	const output = blocks.map((b, index) => {
		const mark = plain ? '' : prefix === '1. ' ? index + 1 + '. ' : prefix;
		const base = at + b.indent,
			oldEnd = base + b.old.length;
		const delta = (pos: number) =>
			pos < base ? 0 : pos < oldEnd ? base + mark.length - pos : mark.length - b.old.length;
		movedStart += delta(start);
		movedEnd += delta(end);
		at += b.line.length + 1;
		return b.line.slice(0, b.indent) + mark + b.line.slice(b.indent + b.old.length);
	});
	return {
		text: text.slice(0, from) + output.join('\n') + text.slice(to),
		start: movedStart,
		end: movedEnd,
	};
}

export const textFonts = ['system', 'serif', 'mono'] as const;
export type TextFont = (typeof textFonts)[number];
export const textSizes = [14, 16, 18, 20, 24, 32] as const;

export function typeEdit(
	text: string,
	start: number,
	end: number,
	font: TextFont,
	size: number,
): Edit {
	const suffix = ']{tn:' + font + ':' + size + '}';
	const selection = text.slice(start, end);
	const formatted = selection
		.split('\n')
		.map((line) => (!line && selection ? '' : '[' + line + suffix))
		.join('\n');
	return {
		text: text.slice(0, start) + formatted + text.slice(end),
		start: start + 1,
		end: start + formatted.length - suffix.length,
	};
}
