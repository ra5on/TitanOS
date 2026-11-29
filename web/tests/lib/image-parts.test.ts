import { describe, expect, it } from 'vitest';
import { imageParts } from '../../src/lib/image-parts.ts';

describe('imageParts', () => {
	it('splits after "/" and ":" only', () => {
		expect(imageParts('ghcr.io/home-assistant/home-assistant:stable')).toEqual([
			'ghcr.io/',
			'home-assistant/',
			'home-assistant:',
			'stable',
		]);
		expect(imageParts('nextcloud:30')).toEqual(['nextcloud:', '30']);
		expect(imageParts('searxng/searxng')).toEqual(['searxng/', 'searxng']);
	});
	it('keeps a registry port and a digest apart', () => {
		expect(imageParts('host:5000/app@sha256:abc')).toEqual([
			'host:',
			'5000/',
			'app@',
			'sha256:',
			'abc',
		]);
	});
	it('gives the whole name back', () => {
		for (const name of ['lscr.io/linuxserver/bambustudio:latest', 'a', ''])
			expect(imageParts(name).join('')).toBe(name);
	});
});
