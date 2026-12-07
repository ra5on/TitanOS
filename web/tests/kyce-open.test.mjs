import { test } from 'node:test';
import assert from 'node:assert/strict';
import { kycePath } from '../src/lib/kyce-app/open.ts';

const decode = (path) => {
	const b64 = path.slice('/?ctx='.length).replace(/-/g, '+').replace(/_/g, '/');
	return JSON.parse(new TextDecoder().decode(Uint8Array.from(atob(b64), (c) => c.charCodeAt(0))));
};

test('Kyce opens with ids only, as base64url, at most 20 items', () => {
	assert.equal(kycePath(), '/');
	assert.equal(kycePath({ from: 'mail', items: [] }), '/');
	const items = Array.from({ length: 25 }, (_, i) => ({
		kind: 'mail',
		id: 'b/INBOX/' + i,
		label: 'Größe ü',
		ref: { uid: String(i) },
	}));
	const path = kycePath({ from: 'mail', items });
	assert.match(path, /^\/\?ctx=[A-Za-z0-9_-]+$/);
	const ctx = decode(path);
	assert.equal(ctx.v, 1);
	assert.equal(ctx.from, 'mail');
	assert.equal(ctx.items.length, 20);
	assert.equal(ctx.items[0].label, 'Größe ü');
});
