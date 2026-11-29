// 1.46 (§127): names that may only break at their separators. An image such
// as "ghcr.io/home-assistant/home-assistant:stable" breaks after "/" or ":"
// only – never inside a part, also not at the hyphen of "home-assistant". A
// container or volume name ("immich-server-1", "paperless_redisdata") may
// also break after "-", "_" and ".". BreakName.svelte shows each part as one
// piece with a break opportunity between them.

/** The separators an image name breaks after. */
export const IMAGE_BREAKS = '/:@';
/** The separators any other name breaks after. */
export const NAME_BREAKS = '/:@_-. ';
/**
 * 1.48 (§131): a file or folder name breaks after a space, "-", "_", ".",
 * "&", "+" or "," – "Alicia&|Patrick", never "Alicia&Patri|ck".
 */
export const FILE_BREAKS = ' -_.&+,';

/** The parts of a name, each ending with its separator (the last without). */
export function breakParts(text: string, separators = IMAGE_BREAKS): string[] {
	const parts: string[] = [];
	let current = '';
	for (const ch of text) {
		current += ch;
		if (separators.includes(ch)) {
			parts.push(current);
			current = '';
		}
	}
	if (current) parts.push(current);
	return parts;
}

/** The parts of an image name. */
export const imageParts = (image: string) => breakParts(image, IMAGE_BREAKS);
