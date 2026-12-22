import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync, writeFileSync } from 'node:fs';
import { parse } from 'yaml';
import { build, check, generateSecret, readTemplate } from '../src/lib/compose/template.ts';

// The server fills in templates as well (installations over MCP, Go package
// apptemplate). Both sides are checked against the same examples:
// template_test.go reads the files this test compares with. After a change
// of template.ts, UPDATE_EXAMPLES=1 writes them anew; the Go test then says
// what the server has to follow.
const dir = new URL('../../backend/internal/apptemplate/testdata/', import.meta.url);
const read = (file) => readFileSync(new URL(file, dir), 'utf8');
const expectedFile = new URL('expected.json', dir);
const plain = (value) => JSON.parse(JSON.stringify(value));

/** The example shares a change may name. */
const SHARES = { Docs: '/mnt/Data/Docs' };

function fill({ template, input, changes }) {
	const used = new Map(Object.entries(input.used));
	const tpl = {
		compose: read(template),
		timezone: 'Europe/Berlin',
		uid: 1001,
		gid: 100,
		appdata: '/mnt/Data/appdata',
		listening: [],
		missingDevices: [],
	};
	const form = readTemplate(tpl, input.name, input.shares, used);
	for (const field of form.vars)
		if (field.origin === 'generated') field.value = `generated-${field.name}`;
	for (const { name, value } of changes.values ?? [])
		for (const field of form.vars) if (field.name === name) field.value = value;
	for (const { container, protocol = 'tcp', host } of changes.ports ?? [])
		for (const field of form.ports)
			if (field.container === String(container) && field.protocol === protocol)
				field.host = String(host);
	for (const { path, share } of changes.shares ?? [])
		for (const field of form.paths)
			if (field.container === path) Object.assign(field, { host: SHARES[share], touched: true });
	const { images, publicUrl, name, tips, main, vars, paths, ports } = form;
	const problems = check(form, ['other'], used);
	const built = build(tpl, form);
	return plain({
		form: { images, publicUrl, name, tips, main, vars, paths, ports },
		problems: {
			images: problems.images,
			name: problems.name,
			vars: problems.vars,
			ports: problems.ports,
			blocking: problems.blocking,
		},
		compose: parse(built.compose),
		env: built.env,
	});
}

const cases = JSON.parse(read('cases.json'));
if (process.env.UPDATE_EXAMPLES)
	writeFileSync(
		expectedFile,
		JSON.stringify(Object.fromEntries(cases.map((c) => [c.name, fill(c)])), null, '\t') + '\n',
	);
const expected = JSON.parse(readFileSync(expectedFile, 'utf8'));

for (const example of cases)
	test(`template example ${example.name}`, () => {
		assert.deepEqual(fill(example), expected[example.name]);
	});

test('generated secrets have the length and letters the server uses', () => {
	assert.match(generateSecret(), /^[A-HJ-NP-Za-km-z2-9]{32}$/);
});
