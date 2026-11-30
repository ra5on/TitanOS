// 1.58 (PLAN §146): code pasted gets its fence by itself, ``` + Enter
// closes its block, the menu's line and mark edits; prose stays prose.
import { expect, test } from 'vitest';
import {
	codeEdit,
	enterEdit,
	insideFence,
	lineEdit,
	looksLikeCode,
	pasteEdit,
	paragraphEdit,
	wrapEdit,
	tableAt,
	tableEdit,
	tableText,
} from '#lib/notes/editing.ts';
import { headingsOf, noteHtml } from '#lib/notes/markdown.ts';

const automation = `alias: Wohnzimmer
trigger:
  - platform: state
    entity_id: binary_sensor.wohnzimmer_motion
    to: 'on'
action:
  - service: light.turn_on`;

test('pasted code is recognised, prose is not', () => {
	expect(looksLikeCode(automation)).toBe('yaml');
	expect(looksLikeCode('{"name": "Anna", "age": 3}')).toBe('json');
	expect(looksLikeCode('sudo apt update\nsudo apt install htop')).toBe('shell');
	expect(looksLikeCode('docker compose up -d')).toBe(''); // one line stays text
	expect(looksLikeCode('Datum: Montag\nOrt: Bendorf')).toBe('');
	expect(looksLikeCode('Einkauf: Milch, Brot und Butter.')).toBe('');
	expect(looksLikeCode('- Milch\n- Brot')).toBe('');
	expect(looksLikeCode('```\nschon ein Block\n```')).toBe('');
});

test('paste fences code at the caret, not inside a block', () => {
	const ed = pasteEdit('Hier:', 5, 5, automation);
	expect(ed?.text).toBe('Hier:\n```yaml\n' + automation + '\n```\n');
	expect(ed?.start).toBe(ed?.text.length);
	expect(pasteEdit('```\n\n```', 4, 4, automation)).toBeNull();
	expect(pasteEdit('', 0, 0, 'nur ein Satz')).toBeNull();
	expect(insideFence('```\nx\n```\nnach', 13)).toBe(false);
	expect(insideFence('```\nx', 5)).toBe(true);
});

test('``` + Enter closes the block, an open one below is left', () => {
	const ed = enterEdit('```yaml', 7);
	expect(ed).toEqual({ text: '```yaml\n\n```', start: 8, end: 8 });
	expect(enterEdit('```\nx\n```', 3)).toBeNull(); // already closed below
	expect(enterEdit('Text', 4)).toBeNull();
	expect(enterEdit('```\ncode\n```', 12)).toBeNull(); // the closing fence itself
});

test('menu edits: code block, checklist, heading, bold', () => {
	expect(codeEdit('a\nls -la\n', 2, 8).text).toBe('a\n```shell\nls -la\n```\n');
	expect(codeEdit('', 0, 0)).toEqual({ text: '```\n\n```\n', start: 4, end: 4 });
	expect(lineEdit('Milch\nBrot', 0, 10, '- [ ] ').text).toBe('- [ ] Milch\n- [ ] Brot');
	expect(lineEdit('- [ ] Milch', 3, 3, '- [ ] ').text).toBe('Milch'); // again: taken away
	expect(lineEdit('Titel', 2, 2, '# ').text).toBe('# Titel');
	const bold = wrapEdit('ein Wort', 4, 8, '**');
	expect(bold.text).toBe('ein **Wort**');
	expect(wrapEdit(bold.text, bold.start, bold.end, '**').text).toBe('ein Wort');
});

// 1.60 (PLAN §147): the table editor, [[links]], #tags and headings.

test('the table at the caret and back', () => {
	const text =
		'Vorher\n\n| Name | IP |\n| --- | --- |\n| homeassistant | 192.168.10.10 |\n| Router | a\\|b |\n\nNachher';
	const t = tableAt(text, text.indexOf('homeassistant'));
	expect(t?.rows).toEqual([
		['Name', 'IP'],
		['homeassistant', '192.168.10.10'],
		['Router', 'a|b'],
	]);
	expect(tableAt(text, 2)).toBeNull();
	const ed = tableEdit(text, t, 0, [...t!.rows, ['NAS', '192.168.10.2']]);
	expect(ed.text).toContain('| NAS           | 192.168.10.2  |');
	expect(ed.text.startsWith('Vorher\n\n| Name')).toBe(true);
	expect(ed.text.endsWith('\n\nNachher')).toBe(true);
	expect(tableText([['A'], ['b']])).toBe('| A   |\n| --- |\n| b   |');
	const fresh = tableEdit('Text', null, 4, [
		['A', 'B'],
		['', ''],
	]);
	expect(fresh.text.startsWith('Text\n\n| A')).toBe(true);
});

test('links, tags and the headings of the contents', () => {
	const html = noteHtml(
		'# Plan\nSiehe [[Urlaub 2027|den Urlaub]] #reise, nicht #1 und a#b\n## Packen',
		'n',
		false,
		{
			open: 'o',
			done: 'd',
			code: 'c',
		},
	);
	expect(html).toContain('<a href="#" class="n-wiki" data-wiki="Urlaub 2027">den Urlaub</a>');
	expect(html).toContain('data-tag="reise"');
	expect(html).not.toContain('data-tag="1"');
	expect(html).not.toContain('data-tag="b"');
	expect(html).toContain('<h2 id="n-h-1">');
	expect(headingsOf('# A\n## B [[C|D]]\n- [ ] eine Checkliste').map((h) => h.text)).toEqual([
		'A',
		'B D',
	]);
});

test('changing a paragraph style preserves selection, replaces existing markers and toggles back', () => {
	const body = '# Heading\n  - Alpha\n  - Beta\nLast';
	const start = body.indexOf('Alpha'),
		end = body.indexOf('Beta') + 4;
	const list = paragraphEdit(body, start, end, '1. ');
	expect(list.text).toBe('# Heading\n  1. Alpha\n  2. Beta\nLast');
	expect(list.text.slice(list.start, list.end)).toBe('Alpha\n  2. Beta');
	const plain = paragraphEdit(list.text, list.start, list.end, '1. ');
	expect(plain.text).toBe('# Heading\n  Alpha\n  Beta\nLast');
	expect(paragraphEdit(body, 4, 4, '## ')).toEqual({
		text: '## Heading\n  - Alpha\n  - Beta\nLast',
		start: 5,
		end: 5,
	});
	expect(paragraphEdit('', 0, 0, '> ')).toEqual({ text: '> ', start: 2, end: 2 });
});
