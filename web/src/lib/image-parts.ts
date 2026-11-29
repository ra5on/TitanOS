// 1.46 (§127): an image name such as "ghcr.io/home-assistant/home-assistant:stable"
// may only break after "/" or ":" – never inside a part, also not at the
// hyphen of "home-assistant". The list shows each part as one unbreakable
// piece with a break opportunity between them.

/** The parts of an image name, each ending with its "/" or ":" (the last without). */
export function imageParts(image: string): string[] {
	return image.split(/(?<=[/:@])/).filter((part) => part !== '');
}
