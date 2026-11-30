// Phosphor Icons (MIT). Bundled locally from the pinned package; see THIRD_PARTY_LICENSES.
import wallSwitchIcon from '@phosphor-icons/core/assets/regular/toggle-left.svg?raw';
import lampIcon from '@phosphor-icons/core/assets/regular/lightbulb.svg?raw';
import wallIcon from '@phosphor-icons/core/assets/regular/wall.svg?raw';
import doorIcon from '@phosphor-icons/core/assets/regular/door.svg?raw';
import windowIcon from '@phosphor-icons/core/assets/regular/squares-four.svg?raw';
import cabinetIcon from '@phosphor-icons/core/assets/regular/dresser.svg?raw';
import tableIcon from '@phosphor-icons/core/assets/regular/desk.svg?raw';
import shelfIcon from '@phosphor-icons/core/assets/regular/books.svg?raw';
import deviceIcon from '@phosphor-icons/core/assets/regular/computer-tower.svg?raw';
import diskIcon from '@phosphor-icons/core/assets/regular/hard-drives.svg?raw';
import apIcon from '@phosphor-icons/core/assets/regular/wifi-high.svg?raw';
import rackIcon from '@phosphor-icons/core/assets/regular/stack.svg?raw';
import monitorIcon from '@phosphor-icons/core/assets/regular/desktop.svg?raw';
import tailnetIcon from '@phosphor-icons/core/assets/regular/share-network.svg?raw';
import folderIcon from '@phosphor-icons/core/assets/regular/folder.svg?raw';
import machineIcon from '@phosphor-icons/core/assets/regular/engine.svg?raw';
import pipeIcon from '@phosphor-icons/core/assets/regular/pipe.svg?raw';
import personIcon from '@phosphor-icons/core/assets/regular/person.svg?raw';
import rectangleIcon from '@phosphor-icons/core/assets/regular/rectangle.svg?raw';
import arrowIcon from '@phosphor-icons/core/assets/regular/arrow-right.svg?raw';
import decisionIcon from '@phosphor-icons/core/assets/regular/diamond.svg?raw';

// These technical schematics are original TitanOS artwork, covered by LICENSE.md.
function diagram(paths: string) {
	return (
		'<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round">' +
		paths +
		'</svg>'
	);
}
const socketIcon = diagram(
	'<rect x="2" y="2" width="20" height="20" rx="4"/><circle cx="12" cy="12" r="7"/><path d="M12 5v2m0 10v2"/><circle cx="9" cy="12" r="1"/><circle cx="15" cy="12" r="1"/>',
);
const fuseIcon = diagram(
	'<rect x="6" y="2" width="12" height="20" rx="2"/><path d="M6 7h12M6 17h12m-9-5 5-3v4l-5 2zM10 4.5h4M10 19.5h4"/>',
);
const panelIcon = diagram(
	'<rect x="2" y="3" width="20" height="18" rx="2"/><path d="M5 8h14M5 16h14M7 10v3m5-3v3m5-3v3"/>',
);
const valveIcon = diagram('<path d="M2 9v10l10-5-10-5Zm20 0v10l-10-5 10-5ZM12 14V5M7 5h10"/>');
const pumpIcon = diagram(
	'<circle cx="11" cy="14" r="7"/><path d="M4 13H1m17 1h4V9h-5M8 21l-1 1m7-1 1 1M9 10l6 4-6 4z"/>',
);
const netSwitchIcon = diagram(
	'<rect x="2" y="6" width="20" height="12" rx="2"/><path d="M5 11h3v3H5zm5.5 0h3v3h-3zm5.5 0h3v3h-3z"/>',
);
const routerIcon = diagram(
	'<rect x="2" y="12" width="20" height="8" rx="2"/><path d="M5 12V4m14 8V4M6 16h1m3 0h1m4 0h3"/>',
);
const benchIcon = diagram('<path d="M2 9h20v3H2zM5 12v9m14-9v9M5 17h14M5 5h4v4H5z"/>');
export const library = {
	wallSwitch: {
		group: 'electrical',
		icon: wallSwitchIcon,
		search: 'Schalter Switch Lichtschalter Wechselschalter',
	},
	socket: {
		group: 'electrical',
		icon: socketIcon,
		search: 'Steckdose Socket Stromanschluss Schuko',
	},
	lamp: { group: 'electrical', icon: lampIcon, search: 'Leuchte Light Lampe Beleuchtung' },
	fuse: {
		group: 'electrical',
		icon: fuseIcon,
		search: 'Sicherung Fuse Leitungsschutzschalter Automat',
	},
	panel: {
		group: 'electrical',
		icon: panelIcon,
		search: 'Verteiler Distribution board Sicherungskasten Unterverteilung',
	},
	wall: { group: 'rooms', icon: wallIcon, search: 'Wand Wall Mauer Trennwand' },
	door: { group: 'rooms', icon: doorIcon, search: 'Tür Door Tuer Zimmertür' },
	window: { group: 'rooms', icon: windowIcon, search: 'Fenster Window Doppelfenster' },
	cabinet: { group: 'rooms', icon: cabinetIcon, search: 'Schrank Cabinet Kleiderschrank' },
	table: { group: 'rooms', icon: tableIcon, search: 'Tisch Table Schreibtisch' },
	shelf: { group: 'rooms', icon: shelfIcon, search: 'Regal Shelving Bücherregal' },
	device: { group: 'network', icon: deviceIcon, search: 'Server Server Rechner Host' },
	disk: { group: 'network', icon: diskIcon, search: 'NAS NAS Netzwerkspeicher Festplatte' },
	netSwitch: {
		group: 'network',
		icon: netSwitchIcon,
		search: 'Switch Network switch Netzwerkverteiler Ethernet',
	},
	router: { group: 'network', icon: routerIcon, search: 'Router Router Gateway' },
	ap: { group: 'network', icon: apIcon, search: 'Access Point Access point WLAN Zugangspunkt' },
	rack: { group: 'network', icon: rackIcon, search: 'Rack Rack Serverschrank' },
	monitor: { group: 'network', icon: monitorIcon, search: 'Monitor Monitor Bildschirm' },
	tailnet: { group: 'network', icon: tailnetIcon, search: 'Netzwerk Network Netz Verknüpfung' },
	folder: { group: 'network', icon: folderIcon, search: 'Ordner Folder Verzeichnis' },
	bench: { group: 'workshop', icon: benchIcon, search: 'Werkbank Workbench Arbeitstisch' },
	machine: { group: 'workshop', icon: machineIcon, search: 'Maschine Machine Motor' },
	pipe: { group: 'workshop', icon: pipeIcon, search: 'Rohr Pipe Rohrleitung' },
	valve: { group: 'workshop', icon: valveIcon, search: 'Ventil Valve Absperrhahn' },
	pump: { group: 'workshop', icon: pumpIcon, search: 'Pumpe Pump Umwälzpumpe' },
	person: { group: 'flow', icon: personIcon, search: 'Person Person Mensch Benutzer' },
	rectangle: { group: 'flow', icon: rectangleIcon, search: 'Rechteck Rectangle Prozess Kasten' },
	arrow: { group: 'flow', icon: arrowIcon, search: 'Pfeil Arrow Richtung' },
	decision: {
		group: 'flow',
		icon: decisionIcon,
		search: 'Entscheidung Decision Raute Verzweigung',
	},
} as const;
export type SymbolID = keyof typeof library;
export const symbolIDs = Object.keys(library) as SymbolID[];
export const groups = ['electrical', 'rooms', 'network', 'workshop', 'flow'] as const;
