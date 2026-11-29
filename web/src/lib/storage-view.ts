type Navigation = {
	account: string;
	tab: 'volumes' | 'disks';
	query: string;
	filter: string;
	volume: string;
	sort: string;
	selected: string;
	disk: string;
	scroll: number;
};
// 1.44: Volumes and Platten are pages of their own; each keeps its own place.
let kept: { account: string; pages: Partial<Record<Navigation['tab'], Navigation>> } | undefined;
export function storageNavigation(account: string, tab: Navigation['tab'] = 'volumes'): Navigation {
	if (kept?.account !== account) kept = { account, pages: {} };
	return (kept.pages[tab] ??= {
		account,
		tab,
		query: '',
		filter: 'all',
		volume: '',
		sort: 'name',
		selected: '',
		disk: '',
		scroll: 0,
	});
}
