// 1.56 (PLAN §140): the Markdown of Notizen – checkboxes know their line
// (also after a code block with "[ ]" in it), code is recognised and
// coloured, HTML and foreign links stay harmless, the app mode of /notizen.
import { expect, test } from 'vitest';
import { belowOf, toggleLine, treeOrder } from '#lib/notes/api.ts';
import { changeTask } from '#lib/notes/checklist.ts';
import { guessLanguage, noteHtml } from '#lib/notes/markdown.ts';
import { isNotesPath, notesAppMode } from '#lib/notes-app.ts';

const labels = { open: 'offen', done: 'erledigt', code: 'erkannt' };

test('a checkbox ticks exactly its line', () => {
	const text = '# Liste\n```\n- [ ] kein Punkt\n```\n- [ ] Milch\n- [x] Brot\n';
	const html = noteHtml(text, 'n1', false, labels);
	const lines = [...html.matchAll(/data-line="(\d+)"/g)].map((m) => Number(m[1]));
	expect(lines).toEqual([4, 5]);
	expect(toggleLine(text, 4)).toContain('- [x] Milch');
	expect(toggleLine(text, 5)).toContain('- [ ] Brot');
	expect(toggleLine(text, 0)).toBe(text); // a line without a box stays
	expect(noteHtml(text, 'n1', true, labels)).toContain('disabled');
});

test('code is recognised and coloured, HTML stays text', () => {
	expect(guessLanguage('sudo apt update\ndocker ps')).toBe('shell');
	expect(guessLanguage('{"a": 1}')).toBe('json');
	expect(guessLanguage('package main\nfunc main() {}')).toBe('go');
	expect(guessLanguage('def f(x):\n    return x')).toBe('python');
	expect(guessLanguage('SELECT * FROM t')).toBe('sql');
	expect(guessLanguage('Einfach ein Satz.')).toBe('');
	const html = noteHtml('```\nconst a = 1\n```\n<script>alert(1)</script>', 'n1', false, labels);
	expect(html).toContain('data-lang="javascript"');
	expect(html).toContain('class="t-k"');
	expect(html).not.toContain('<script>');
});

test('links: attachments of the note, never javascript:', () => {
	const html = noteHtml(
		'![Bild](att:0123456789abcdef) [x](javascript:alert(1)) [y](https://example.org)',
		'g.1',
		false,
		labels,
	);
	expect(html).toContain('/api/v1/notes/notes/g.1/attachments/0123456789abcdef');
	expect(html).not.toContain('href="javascript');
	expect(html).toContain('rel="noopener noreferrer"');
	// Pictures of other hosts are no request of the page.
	expect(noteHtml('![a](https://evil.example/x.png)', 'n', false, labels)).not.toContain('<img');
	expect(noteHtml('![a](/api/v1/system/reboot)', 'n', false, labels)).not.toContain('<img');
});

test('folders in tree order and below', () => {
	const f = [
		{ id: 'b', name: 'B' },
		{ id: 'a', name: 'A' },
		{ id: 'c', name: 'C', parent: 'a' },
	];
	expect(treeOrder(f).map((x) => x.id)).toEqual(['a', 'c', 'b']);
	expect([...belowOf(f, 'a')].sort()).toEqual(['a', 'c']);
});

test('/notizen?app=1 is the web app of its own', () => {
	const url = (s: string) => new URL('http://nas' + s);
	expect(isNotesPath('/notizen')).toBe(true);
	expect(isNotesPath('/notizenx')).toBe(false);
	expect(notesAppMode(url('/notizen?app=1'), () => false)).toBe(true);
	expect(notesAppMode(url('/agent?app=1'), () => false)).toBe(false);
});

test('empty checklist items are interactive and items inside code stay text', () => {
	const html = noteHtml('# Liste\n- [ ] \n- [x] Brot\n\n```\n- [ ] Code\n```', 'n1', false, {
		...labels,
		empty: 'Punkt eingeben',
		actions: 'Aktionen',
	});
	expect(html.match(/class="n-check"/g)).toHaveLength(2);
	expect(html).toContain('aria-label="Brot, erledigt"');
	expect(html).toContain('aria-label="Punkt eingeben, offen"');
});

test('moving a checklist entry keeps nested text and spacing with its parent', () => {
	const original = '- [ ] Reise\n  - [x] Pass\n\n- [ ] Milch\n\nAbsatz';
	const first = { start: 0, end: 3 };
	const second = { start: 3, end: 5 };
	expect(changeTask(original, first, 'down', '', second)).toBe(
		'- [ ] Milch\n\n- [ ] Reise\n  - [x] Pass\n\nAbsatz',
	);
	expect(changeTask(original, first, 'remove')).toBe('\n- [ ] Milch\n\nAbsatz');
});
