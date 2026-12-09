// The Kyce views can also run in the Android WebView of the Kyce app, where the
// popup of a <datalist> crashes the app (1.90: "Lokales Ollama-Modell"). Use a select.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readdirSync, readFileSync } from 'node:fs';
import { join } from 'node:path';

const roots = ['src/lib/kyce-app', 'src/lib/kyce', 'src/routes/kyce'];
function files(dir) {
	return readdirSync(dir, { withFileTypes: true }).flatMap((e) =>
		e.isDirectory()
			? files(join(dir, e.name))
			: e.name.endsWith('.svelte')
				? [join(dir, e.name)]
				: [],
	);
}
test('no datalist in views the Kyce app bundles', () => {
	for (const f of roots.flatMap(files)) assert.ok(!/<datalist\b/.test(readFileSync(f, 'utf8')), f);
});
