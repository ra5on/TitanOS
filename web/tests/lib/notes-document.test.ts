import { expect, test } from 'vitest';
import { documentPieces, editCell, changeTable, cellsIn } from '#lib/notes/document.ts';
import { renderedNote, inlineNote } from '#lib/notes/markdown.ts';
import { asFence, parseBlock } from '#lib/notes/blocks.ts';
const labels = { open: 'Offen', done: 'Erledigt', code: 'Code' };
const pieces = (text: string) => {
	const r = renderedNote(text, '123', false, labels, true);
	return documentPieces(text, r.objects, r.blocks);
};
test('1.66 document objects remain editable without touching adjacent code, links, or drawings', () => {
	const drawing = asFence({
		kind: 'draw',
		nodes: [{ id: 'a', symbol: 'tailnet', x: 10, y: 15, label: 'Switch' }],
		edges: [],
	});
	const source = [
		'# Altbestand',
		'',
		'[[Seite]]',
		'',
		'| Teil | Wert |',
		'| :--- | ---: |',
		'| A\\|B | 2 |',
		'',
		'- [ ] Alt',
		'',
		'```md',
		'- [ ] im Code',
		'| x | y |',
		'```',
		'',
		drawing,
	].join('\r\n');
	const doc = pieces(source);
	expect(doc.filter((p) => p.kind === 'task')).toHaveLength(1);
	expect(doc.filter((p) => p.kind === 'tool')).toHaveLength(1);
	const table = doc.find((p) => p.kind === 'table')!;
	expect(cellsIn(table.value.split('\n')[2])[0].value).toBe('A|B');
	const changed =
		source.slice(0, table.start) + editCell(table.value, 2, 1, '4') + source.slice(table.end);
	expect(changed).toBe(source.replace('B | 2 |', 'B | 4 |'));
	const tail = doc.at(-1)!;
	expect(
		source.slice(0, tail.start) + tail.prefix + 'Weiter' + tail.suffix + source.slice(tail.end),
	).toBe(source + '\nWeiter');
	const gap = pieces(drawing + '\n' + drawing).find((p) => p.kind === 'text' && p.from === 3)!;
	expect(gap.suffix).toBe('\n');
});
test('table operations preserve alignment, literal pipes and hidden trailing cells', () => {
	const old = '| A | B |\n| :--- | ---: |\n| x\\|y | 2 | Reserve |';
	const added = changeTable(old, 2, 0, 'colAdd');
	expect(added.split('\n')[1]).toBe('| :--- | --- | ---: |');
	expect(changeTable(added, 2, 1, 'colRemove')).toBe(old);
	expect(changeTable(changeTable(old, 2, 1, 'rowAdd'), 3, 1, 'rowRemove')).toBe(old);
	expect(editCell(editCell(old, 2, 1, ''), 2, 1, '4')).toBe(old.replace(' | 2 |', ' | 4 |'));
	expect(cellsIn(editCell(old, 2, 0, 'z|w').split('\n')[2])[0].value).toBe('z|w');
	expect(inlineNote('[[Ziel]]', 'test')).toContain('data-wiki');
});
test('old and transformed shapes survive, invalid and future forms fall back to source', () => {
	const old = {
		kind: 'draw',
		nodes: [{ id: 'a', symbol: 'tailnet', label: 'Switch', x: 25, y: 40 }],
		edges: [],
	};
	expect(parseBlock(JSON.stringify(old))).toEqual(old);
	const shape = { ...old.nodes[0], rotation: 45, scale: 1.2, symbol: 'socket' };
	expect(parseBlock(JSON.stringify({ ...old, nodes: [shape] }))?.kind).toBe('draw');
	expect(parseBlock(JSON.stringify({ ...old, nodes: [{ ...shape, scale: -1 }] }))).toBeNull();
});
