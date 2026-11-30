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
	wrapEdit,
} from '#lib/notes/editing.ts';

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
