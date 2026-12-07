// A folder of a share, as the file manager names it (root "share/<name>").
export type FolderRef = { root: string; path: string };

/** A folder for people: "Dokumente › Rechnungen". */
export function place(f: FolderRef): string {
	const share = f.root.replace(/^share\//, '');
	return f.path ? `${share} › ${f.path.split('/').join(' › ')}` : share;
}
