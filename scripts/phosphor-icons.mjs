#!/usr/bin/env node
// 1.42 (§127, owner 28.11.2026: "die ganzen Symbole … deutlich schöner …
// Professioneller", "überall"): TitanOS draws its symbols with Phosphor
// Icons (MIT, @phosphor-icons/core, a devDependency so the licence inventory
// lists it). This script writes only the symbols TitanOS uses into
// web/src/lib/components/phosphor.gen.ts; run it after changing a mapping:
//   node scripts/phosphor-icons.mjs
// It stops when a name is missing, so a typo never ships an empty symbol.
import { readFileSync, writeFileSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';

const root = join(dirname(fileURLToPath(import.meta.url)), '..');
const assets = join(root, 'web/node_modules/@phosphor-icons/core/assets');

/** Icon.svelte names → Phosphor names (regular and fill are written). */
export const ICONS = {
	menu: 'list',
	sparkle: 'sparkle',
	pin: 'push-pin',
	clip: 'paperclip',
	bulb: 'lightbulb',
	activity: 'pulse',
	clock: 'clock',
	chip: 'cpu',
	chevronDown: 'caret-down',
	chevronUp: 'caret-up',
	chevronLeft: 'caret-left',
	chevronRight: 'caret-right',
	users: 'users',
	box: 'cube',
	gear: 'gear-six',
	palette: 'palette',
	restart: 'arrow-clockwise',
	power: 'power',
	logout: 'sign-out',
	globe: 'globe',
	grip: 'dots-six-vertical',
	trash: 'trash',
	close: 'x',
	minus: 'minus',
	plus: 'plus',
	cut: 'scissors',
	sort: 'arrows-down-up',
	info: 'info',
	edit: 'pencil-simple',
	newChat: 'note-pencil',
	resize: 'arrows-out-simple',
	check: 'check',
	key: 'key',
	copy: 'copy',
	folder: 'folder',
	file: 'file',
	upload: 'upload-simple',
	download: 'download-simple',
	pause: 'pause',
	play: 'play',
	stop: 'stop',
	volume: 'speaker-high',
	volumeOff: 'speaker-slash',
	mic: 'microphone',
	photo: 'image',
	external: 'arrow-square-out',
	tailnet: 'graph',
	bell: 'bell',
	chat: 'chat-circle',
	send: 'paper-plane-right',
	disk: 'hard-drive',
	arrowLeft: 'arrow-left',
	arrowRight: 'arrow-right',
	arrowUp: 'arrow-up',
	arrowDown: 'arrow-down',
	star: 'star',
	more: 'dots-three',
	search: 'magnifying-glass',
	list: 'list-bullets',
	grid: 'squares-four',
	gridSmall: 'dots-nine',
	columns: 'columns',
	image: 'image-square',
	video: 'film-strip',
	audio: 'music-notes',
	archive: 'archive',
	fileText: 'file-text',
	disc: 'disc',
	tool: 'wrench',
	select: 'check-square',
	paste: 'clipboard-text',
	refresh: 'arrows-clockwise',
	sidebar: 'sidebar-simple',
	maximize: 'corners-out',
	camera: 'camera',
	move: 'arrows-out-cardinal',
	terminal: 'terminal-window',
	keyboard: 'keyboard',
	monitor: 'monitor',
	memory: 'memory',
	gpu: 'graphics-card',
	npu: 'circuitry',
	windows: 'windows-logo',
	linux: 'linux-logo',
	eye: 'eye',
	undo: 'arrow-u-up-left',
	redo: 'arrow-u-up-right',
	lock: 'lock-simple',
	unlock: 'lock-simple-open',
	battery: 'battery-full',
	home: 'house',
	zap: 'lightning',
	shield: 'shield-check',
	mail: 'envelope-simple',
	reply: 'arrow-bend-up-left',
	replyAll: 'arrow-bend-double-up-left',
	forward: 'arrow-bend-up-right',
	flag: 'flag',
	filter: 'funnel',
	device: 'device-mobile',
	calendar: 'calendar-blank',
	person: 'user',
	phone: 'phone',
	place: 'map-pin',
	cake: 'cake',
	repeat: 'repeat',
	note: 'note',
	book: 'book-open',
	// 1.43: the context menu of the file manager.
	duplicate: 'copy-simple',
	link: 'link',
	fileZip: 'file-zip',
	newWindow: 'app-window',
	// 1.44: storage and virtual machines.
	moon: 'moon',
	sun: 'sun',
	layers: 'stack',
	heartbeat: 'heartbeat',
	warning: 'warning',
	drives: 'hard-drives',
	// 1.56: Notizen.
	checklist: 'list-checks',
	code: 'code',
};

/** Program symbols of the desktop (DesktopIcon glyph → Phosphor, fill). */
export const GLYPHS = {
	files: 'folder-simple',
	docker: 'cube',
	vm: 'desktop',
	lxc: 'cube-transparent',
	storage: 'hard-drives',
	shares: 'share-network',
	backup: 'clock-counter-clockwise',
	store: 'storefront',
	monitor: 'chart-line-up',
	logs: 'scroll',
	terminal: 'terminal-window',
	shield: 'shield-check',
	settings: 'gear-six',
	nvr: 'security-camera',
	calendar: 'calendar-blank',
	contacts: 'address-book',
	mail: 'envelope-simple',
	users: 'users-three',
	planner: 'calendar-check',
	account: 'user-circle',
	overview: 'squares-four',
	screen: 'monitor-play',
	updates: 'arrows-clockwise',
	notes: 'notepad',
};

function inner(weight, name) {
	const file = join(assets, weight, weight === 'regular' ? `${name}.svg` : `${name}-${weight}.svg`);
	let svg;
	try {
		svg = readFileSync(file, 'utf8');
	} catch {
		throw new Error(`Phosphor has no ${weight} symbol "${name}"`);
	}
	const body = /<svg[^>]*>([\s\S]*)<\/svg>/.exec(svg)?.[1];
	if (!body) throw new Error(`cannot read ${file}`);
	// Only the drawing: Phosphor's own 256×256 frame rectangle is dropped.
	return body.replace(/<rect width="256" height="256" fill="none"\/>/g, '').trim();
}

const pkg = JSON.parse(readFileSync(join(assets, '..', 'package.json'), 'utf8'));
const line = (o) => JSON.stringify(o);
const icons = Object.fromEntries(
	Object.entries(ICONS).map(([k, n]) => [k, { regular: inner('regular', n), fill: inner('fill', n) }]),
);
const glyphs = Object.fromEntries(Object.entries(GLYPHS).map(([k, n]) => [k, inner('fill', n)]));
const out = `// Generated by scripts/phosphor-icons.mjs from @phosphor-icons/core ${pkg.version}
// (MIT, https://phosphoricons.com). Do not edit by hand.
/* eslint-disable */
export const PHOSPHOR: Record<string, { regular: string; fill: string }> = ${line(icons)};
export const PHOSPHOR_GLYPHS: Record<string, string> = ${line(glyphs)};
`;
writeFileSync(join(root, 'web/src/lib/components/phosphor.gen.ts'), out);
console.log(`phosphor ${pkg.version}: ${Object.keys(icons).length} symbols, ${Object.keys(glyphs).length} program symbols`);
