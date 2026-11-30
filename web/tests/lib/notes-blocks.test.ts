import { expect, test } from 'vitest';
import {
	asFence,
	calculate,
	newBlock,
	parseBlock,
	replaceBlock,
	result,
} from '#lib/notes/blocks.ts';
import { noteHtml, openTasksIn, remapNoteAttachment, renderedNote } from '#lib/notes/markdown.ts';
import { typeEdit } from '#lib/notes/editing.ts';
import { matchesFilter } from '#lib/notes/workspace.ts';
import type { Note } from '#lib/notes/api.ts';
const labels = { open: 'open', done: 'done', code: 'code' };

test('free calculations and salary, including malformed input', () => {
	for (const [expr, value] of [
		['(2,5 + 2) × 4', 18],
		['−(10 + 3) ÷ 2', -6.5],
		['120 * 15%', 18],
		['1/0', null],
		['2 2', null],
		['', null],
		['Math.random()', null],
		['2+(3', null],
	] as const)
		expect(calculate(expr)).toBe(value);
	const calc = newBlock('calc');
	if (calc.kind !== 'calc') throw new Error('expected calculator');
	expect(
		result({ ...calc, mode: 'salary', fields: { ...calc.fields, salary: [24, 40, 52] } }),
	).toBe(4160);
});
test('structured documents round-trip next to text, code and checklists', () => {
	const deck = {
		kind: 'slides' as const,
		slides: Array.from({ length: 36 }, () => ({ title: 'Plan', body: 'a'.repeat(4600) })),
	};
	const raw = asFence(deck),
		text =
			'# Plan\n\n' +
			raw +
			'\n\n- [ ] Offen\n  - [ ] Kind\n- [x] Fertig\n\n````md\n' +
			raw +
			'\n- [ ] Beispiel\n````';
	const { blocks } = renderedNote(text, '', false, labels, true);
	expect(blocks).toHaveLength(1);
	expect(blocks[0].block).toEqual(deck);
	const changed = replaceBlock(text, blocks[0], {
		kind: 'slides',
		slides: [{ title: 'Neu', body: '' }],
	});
	expect(changed).toContain('# Plan\n\n```titanos-note');
	expect(changed).toContain('Beispiel\n````');
	expect(openTasksIn(changed).map((x) => x.title)).toEqual(['Offen', 'Kind']);
	expect(parseBlock('{"kind":"future"}')).toBeNull();
	expect(parseBlock('{"kind":"draw","nodes":[],"edges":[["a","b"]]}')).toBeNull();
});
test('PDF sources survive attachment rekeying and reject invalid page references', () => {
	const old = 'aaaabbbb00000001',
		next = 'aaaabbbb00000002';
	const ref = {
		kind: 'pdf' as const,
		key: 'source',
		attachment: old,
		page: 2,
		caption: 'Anschluss',
		region: { x: 0.1, y: 0.3, w: 0.5, h: 0.2 },
	};
	const text = asFence(ref) + '\n[Datei](att:' + old + ')';
	const migrated = remapNoteAttachment(text, old, next);
	expect(renderedNote(migrated, '', false, labels, true).blocks[0].block).toEqual({
		...ref,
		attachment: next,
	});
	expect(migrated).toContain('](att:' + next + ')');
	expect(parseBlock(JSON.stringify({ ...ref, region: { ...ref.region, w: 3 } }))).toBeNull();
	expect(parseBlock(JSON.stringify({ ...ref, page: 0 }))).toBeNull();
});
test('font formatting permits only the note fonts and sizes and preserves escaping', () => {
	const r = typeEdit('Mein Plan', 5, 9, 'serif', 20);
	expect(noteHtml(r.text, '', false, labels)).toContain(
		'class="n-font-serif" style="font-size:20px">Plan</span>',
	);
	expect(noteHtml('[<x>]{tn:mono:18}', '', false, labels)).toContain('&lt;x&gt;');
	expect(noteHtml('[X]{tn:bad:44}', '', false, labels)).not.toContain('style=');
});
test('saved filters intersect words, tags and attachment types', () => {
	const n: Note = {
		id: 'n',
		title: 'Werkstatt',
		created: '',
		updated: '',
		rev: 1,
		size: 20,
		pinned: true,
		tags: ['Planung'],
		attachments: [{ id: 'p', name: 'Plan.PDF', type: '', size: 10, created: '' }],
	};
	expect(matchesFilter(n, 'Werk #planung has:pdf is:pinned')).toBe(true);
	expect(matchesFilter(n, '#privat has:files')).toBe(false);
});
