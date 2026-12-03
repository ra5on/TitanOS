// 1.73: the glass slider keeps every step, and the phone's surfaces follow it.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import {
	cssVariables,
	defaultAppearance,
	deskAlpha,
	glassOf,
	liquidOf,
	phoneAlpha,
	resolvePalette,
	sanitizeAppearance,
} from '../src/lib/theme/themes.ts';

test('every slider step comes back as itself', () => {
	for (let v = 0; v <= 100; v += 5) assert.equal(liquidOf(glassOf(v)), v, `step ${v}`);
	assert.equal(glassOf(70), 28);
	// Values stored by older versions (steps of 5) still land on a step.
	for (let g = 5; g <= 80; g += 5) assert.equal(liquidOf(g) % 5, 0);
});

test('the phone follows the slider in light and dark', () => {
	for (const theme of ['hell', 'graphit']) {
		const at = (v) => {
			const a = sanitizeAppearance({ ...defaultAppearance(), theme, glass: glassOf(v) });
			return phoneAlpha(a, resolvePalette(a, true));
		};
		assert.ok(at(100) > at(70) && at(70) > at(40), `${theme}: more opaque to the right`);
		const a = sanitizeAppearance({ ...defaultAppearance(), theme, glass: glassOf(70) });
		const p = resolvePalette(a, true);
		assert.equal(phoneAlpha(a, p), p.dark ? deskAlpha(a, p) : Math.max(deskAlpha(a, p), 0.62));
		assert.match(cssVariables(a, true)['--phone-surface'], /^#|^rgb/);
	}
});

test('flat look keeps the phone solid', () => {
	const a = sanitizeAppearance({ ...defaultAppearance(), style: 'flat', glass: 0, blur: 0 });
	assert.equal(phoneAlpha(a, resolvePalette(a, true)), 1);
});

test('the legacy solid endpoint disables old blur without requiring settings changes', async () => {
	const { accountLook } = await import('../src/lib/theme/themes.ts');
	const old = sanitizeAppearance({ ...defaultAppearance(), style: 'glass', glass: 5, blur: 30 });
	const solid = accountLook(old);
	assert.equal(solid.style, 'flat');
	assert.equal(solid.glass, 0);
	assert.equal(solid.blur, 0);
	assert.equal(cssVariables(solid, false)['--desk-blur'], '0px');
	assert.equal(cssVariables(solid, false)['--desk-alpha'], '1.00');
	assert.equal(accountLook({ ...old, glass: glassOf(95) }).style, 'glass');
});
