// 1.98: an unexpected error of a page (a crash while it is drawn, a part of
// the program that could not be loaded) reaches +error.svelte with its own
// message instead of SvelteKit's "Internal Error", so that a report says
// which part failed. Errors the pages raise on purpose keep their text.
import type { HandleClientError } from '@sveltejs/kit/hooks';

export const handleError: HandleClientError = ({ error, kind }) => {
	if (kind !== 'unknown') return;
	console.error(error);
	if (error instanceof Error) {
		const text = `${error.name}: ${error.message}`;
		return { message: error.message ? text : error.name };
	}
	return { message: String(error) };
};
