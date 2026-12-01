#!/usr/bin/env node
// PLAN 116: TitanOS-Stil für die native Android-App ohne Doppelpflege.
//
// Liest die Theme-Variablen aus web/src/app.css (Graphit als Vorgabe, die
// Hinweisfarben für hell und dunkel, --icon-square-*, Radien, Abstände,
// Schriftgrößen), die Paletten Graphit/Hell und die Akzentfarbe aus
// web/src/lib/theme/themes.ts sowie GLYPHS/GRADIENTS aus
// web/src/lib/desktop/DesktopIcon.svelte und erzeugt daraus Kotlin-Dateien
// (Farben, Maße, Programmsymbole als ImageVector) für das Repo
// TitanOS-Android. Dazu kommt die Schrift des Webs (--font-sans/--font-mono,
// IBM Plex, OFL-1.1) aus @fontsource als TTF-Ressource.
//
// 1.68 (PLAN 148 C8/D): dazu der iOS-Look und das Glas des Webs 1.67.
// - Programmsymbole wie im Web: Phosphor (web/src/lib/components/
//   phosphor.gen.ts, MIT) für jedes Programm aus lib/desktop/apps.ts und die
//   übrigen PHOSPHOR_GLYPHS, Fotos (Phosphor „image“) und Glocke (Phosphor
//   „bell“); nur der Agent behält sein eigenes Symbol aus DesktopIcon.
// - web/src/ios.css: Radius 20, Zeilen 6,5 %/10 % und Trennlinien 11 % der
//   Textfarbe, Felder, Symbolkacheln, Glas der Handy-Seiten (Fläche 62 %).
// - web/src/nordlicht.css und nordlicht-phone.css: dunkler Glaston
//   rgb(19 43 53), Linien 17 % der Textfarbe, Unschärfe und Sättigung, feste
//   Flächen bei „Transparenz reduzieren“.
// - themes.ts: Deckkraft der Glasflächen (deskAlpha, glassAlpha), Grenzen und
//   Werkseinstellung von Transparenz und Unschärfe, Unschärfe ×1,2; dazu der
//   Regler „Deckkraft“ aus routes/settings/appearance/+page.svelte.
// Jeder Wert wird aus den Quellen gelesen; fehlt einer, bricht das Skript ab.
// Die bisherigen Namen der Kotlin-Dateien bleiben, es kommen nur Mitglieder
// hinzu (neu: TitanGlass.kt).
//
//   node web/scripts/android-theme.mjs ../TitanOS-Android
//
// Node 24, keine Abhängigkeiten. Schreibt nur unterhalb des Zielordners.
import { readFileSync, writeFileSync, mkdirSync, existsSync } from 'node:fs';
import { dirname, join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';
import { inflateSync } from 'node:zlib';

const repo = resolve(dirname(fileURLToPath(import.meta.url)), '..', '..');
const target = process.argv[2] ? resolve(process.argv[2]) : '';
if (!target || !existsSync(join(target, 'settings.gradle.kts'))) {
	console.error('Aufruf: node web/scripts/android-theme.mjs <Pfad zu TitanOS-Android>');
	process.exit(2);
}
const read = (p) => readFileSync(join(repo, p), 'utf8');
const KT_PKG = 'io.github.ra5on.titanos.ui.generated';
const KT_DIR = join(target, 'core-ui/src/main/kotlin', ...KT_PKG.split('.'));
const FONT_DIR = join(target, 'core-ui/src/main/res/font');
const HEADER = `// Erzeugt von TitanOS/web/scripts/android-theme.mjs – nicht von Hand ändern.
// Quellen: web/src/app.css, web/src/ios.css, web/src/nordlicht.css, web/src/nordlicht-phone.css,
// web/src/lib/theme/themes.ts, web/src/routes/settings/appearance/+page.svelte,
// web/src/lib/desktop/DesktopIcon.svelte, web/src/lib/desktop/apps.ts,
// web/src/lib/components/phosphor.gen.ts (Phosphor Icons, MIT).
`;

// ---------- app.css ----------
const css = read('web/src/app.css');
/** Variablen des ersten Blocks mit diesem Selektor (Kommentare entfernt). */
function blockIn(text, file, selector) {
	const start = text.indexOf(selector + ' {');
	if (start < 0) throw new Error(`${file}: ${selector} fehlt`);
	const end = text.indexOf('\n}', start);
	const body = text.slice(start, end).replace(/\/\*[\s\S]*?\*\//g, '');
	const vars = {};
	for (const m of body.matchAll(/--([a-z0-9-]+):\s*([^;]+);/g)) vars[m[1]] = m[2].trim();
	return vars;
}
const block = (selector) => blockIn(css, 'app.css', selector);
/** Wert einer Variablen; ohne sie bricht das Skript ab. */
function need(vars, file, name) {
	if (vars[name] === undefined) throw new Error(`${file}: --${name} fehlt`);
	return vars[name];
}
/** Erste Gruppe eines Musters; ohne Treffer bricht das Skript ab. */
function match(text, file, re, what) {
	const m = text.match(re);
	if (!m) throw new Error(`${file}: ${what} nicht gefunden`);
	return m;
}
const root = block(':root');
const darkMode = block("[data-mode='dark']");
const lightMode = block("[data-mode='light']");

// ---------- themes.ts ----------
const themes = read('web/src/lib/theme/themes.ts');
function palette(id) {
	const m = themes.match(new RegExp(`\\n\\t${id}: \\{([\\s\\S]*?)\\n\\t\\}`));
	if (!m) throw new Error(`themes.ts: Palette ${id} fehlt`);
	const p = {};
	for (const e of m[1].matchAll(/(\w+): '(#[0-9A-Fa-f]{6})'/g)) p[e[1]] = e[2].toLowerCase();
	return p;
}
const graphit = palette('graphit');
const hell = palette('hell');
const accentMatch = themes.match(/blau: \{ hex: '(#[0-9A-Fa-f]{6})', dark: '(#[0-9A-Fa-f]{6})' \}/);
const onDark = themes.match(/ON_ACCENT_DARK: Hex = '(#[0-9A-Fa-f]{6})'/)[1].toLowerCase();
const onLight = themes.match(/ON_ACCENT_LIGHT: Hex = '(#[0-9A-Fa-f]{6})'/)[1].toLowerCase();

// Dieselbe Farbmathematik wie web/src/lib/theme/color.ts.
const toRgb = (h) => {
	const n = parseInt(h.slice(1), 16);
	return [(n >> 16) & 255, (n >> 8) & 255, n & 255];
};
const toHex = (rgb) => '#' + rgb.map((v) => Math.round(v).toString(16).padStart(2, '0')).join('');
const luminance = (h) => {
	const [r, g, b] = toRgb(h).map((v) => {
		const c = v / 255;
		return c <= 0.03928 ? c / 12.92 : Math.pow((c + 0.055) / 1.055, 2.4);
	});
	return 0.2126 * r + 0.7152 * g + 0.0722 * b;
};
const contrast = (a, b) => {
	const x = luminance(a),
		y = luminance(b);
	return (Math.max(x, y) + 0.05) / (Math.min(x, y) + 0.05);
};
const shade = (h, amt) => toHex(toRgb(h).map((v) => v + (amt > 0 ? (255 - v) * amt : v * amt)));
const darkenFor = (h, bg, min) => {
	let c = h;
	for (let i = 0; i < 40 && contrast(c, bg) < min; i++) c = shade(c, -0.05);
	return c;
};
// resolveAccent: dunkle Themes nehmen den Akzent, helle seine dunkle Fassung (mind. 3:1 zum Hintergrund).
const accentDark = accentMatch[1].toLowerCase();
const accentLight = darkenFor(accentMatch[2].toLowerCase(), hell.bg, 3);
const onAccent = (a) => (contrast(a, onDark) >= 4.5 ? onDark : onLight);

// ---------- iOS-Look und Glas (1.68) ----------
/** color-mix(in srgb, var(--<of>) N%, transparent) → N/100. */
function mixShare(v, file, of) {
	const m = String(v).match(
		new RegExp(`^color-mix\\(in srgb, var\\(--${of}\\) ([\\d.]+)%, transparent\\)$`),
	);
	if (!m) throw new Error(`${file}: kein Anteil von --${of}: ${v}`);
	return Number(m[1]) / 100;
}
/** calc(Npx * var(--radius-scale, 1)) → N. */
function scaledPx(v, file) {
	const m = String(v).match(/^calc\(([\d.]+)px \* var\(--radius-scale, 1\)\)$/);
	if (!m) throw new Error(`${file}: kein skalierter Radius: ${v}`);
	return Number(m[1]);
}
const iosCss = read('web/src/ios.css');
const ios = blockIn(iosCss, 'ios.css', ':root');
const iosOf = (name) => need(ios, 'ios.css', name);
const IOS = {
	radius: scaledPx(iosOf('ios-radius'), 'ios.css'),
	radiusTile: scaledPx(iosOf('radius-tile'), 'ios.css'),
	row: mixShare(iosOf('ios-row'), 'ios.css', 'text'),
	rowHover: mixShare(iosOf('ios-row-hover'), 'ios.css', 'text'),
	sep: mixShare(iosOf('ios-sep'), 'ios.css', 'text'),
	fill: mixShare(iosOf('ios-fill'), 'ios.css', 'text'),
	fillHover: mixShare(iosOf('ios-fill-hover'), 'ios.css', 'text'),
};
// Symbolkachel einer Zeile (.srow-ico) und Felder (.field).
{
	const ico = match(
		iosCss,
		'ios.css',
		/\.srow-ico \{[^}]*?width: ([\d.]+)px;[^}]*?border-radius: ([\d.]+)px;/,
		'.srow-ico',
	);
	IOS.symbolTile = Number(ico[1]);
	IOS.symbolTileRadius = Number(ico[2]);
	const field = match(
		iosCss,
		'ios.css',
		/:root:root \.field \{[^}]*?border-radius: (calc\([^;]+\));/,
		'.field',
	);
	IOS.field = scaledPx(field[1], 'ios.css');
}
// Glas der Handy-Seiten: hell die Fläche zu 62 %, dunkel der Glaston.
const phoneGlass = blockIn(iosCss, 'ios.css', ":root[data-nordlicht][data-surface='glass']");
IOS.lightGlass = mixShare(need(phoneGlass, 'ios.css', 'phone-glass'), 'ios.css', 'surface');
if (
	need(
		blockIn(iosCss, 'ios.css', ":root[data-nordlicht][data-surface='glass'][data-mode='dark']"),
		'ios.css',
		'phone-glass',
	) !== 'var(--nord-chrome)'
)
	throw new Error('ios.css: dunkles Handy-Glas ist nicht mehr --nord-chrome');
IOS.glassHover =
	Number(
		match(
			iosCss,
			'ios.css',
			/--ios-fill-hover: color-mix\(in srgb, var\(--text\) ([\d.]+)%, var\(--phone-glass\)\);/,
			'--ios-fill-hover über dem Glas',
		)[1],
	) / 100;

const nordCss = read('web/src/nordlicht.css');
const nord = blockIn(nordCss, 'nordlicht.css', ':root:is([data-nordlicht], [data-nord-desktop])');
const chrome = match(
	need(nord, 'nordlicht.css', 'nord-chrome'),
	'nordlicht.css',
	/^rgb\((\d+) (\d+) (\d+) \/ max\(([\d.]+), var\(--desk-alpha, ([\d.]+)\)\)\)$/,
	'--nord-chrome',
);
const nordBlur = match(
	need(nord, 'nordlicht.css', 'nord-blur'),
	'nordlicht.css',
	/^blur\(var\(--desk-blur, ([\d.]+)px\)\) saturate\(([\d.]+)\)$/,
	'--nord-blur',
);
const NORD = {
	tone:
		'#' +
		chrome
			.slice(1, 4)
			.map((v) => Number(v).toString(16).padStart(2, '0'))
			.join(''),
	toneMin: Number(chrome[4]),
	toneDefault: Number(chrome[5]),
	line: mixShare(need(nord, 'nordlicht.css', 'nord-line'), 'nordlicht.css', 'text'),
	radius: scaledPx(need(nord, 'nordlicht.css', 'nord-radius'), 'nordlicht.css'),
	blurDefault: Number(nordBlur[1]),
	saturation: Number(nordBlur[2]),
};
// „Transparenz reduzieren“ / „mehr Kontrast“: feste Flächen (nordlicht-phone.css).
{
	const phoneCss = read('web/src/nordlicht-phone.css');
	const at = phoneCss.indexOf(
		'@media (prefers-reduced-transparency: reduce), (prefers-contrast: more)',
	);
	if (at < 0) throw new Error('nordlicht-phone.css: Abschnitt für reduzierte Transparenz fehlt');
	const reduced = blockIn(phoneCss.slice(at), 'nordlicht-phone.css', '\t:root[data-nordlicht]');
	NORD.reducedTone = need(reduced, 'nordlicht-phone.css', 'nord-chrome');
	if (!/^#[0-9a-f]{6}$/i.test(NORD.reducedTone))
		throw new Error(`nordlicht-phone.css: --nord-chrome ist keine Farbe: ${NORD.reducedTone}`);
}

// themes.ts: Grenzen, Werkseinstellung und Deckkraft der Glasflächen.
const limit = (name) => {
	const m = match(
		themes,
		'themes.ts',
		new RegExp(`\\n\\t${name}: \\{ min: (\\d+), max: (\\d+), step: (\\d+) \\}`),
		`LIMITS.${name}`,
	);
	return { min: Number(m[1]), max: Number(m[2]), step: Number(m[3]) };
};
const defaults = match(
	themes,
	'themes.ts',
	/style: 'glass',\n\t\tglass: (\d+),\n\t\tblur: (\d+),/,
	'Werkseinstellung glass/blur',
);
const desk = match(
	themes,
	'themes.ts',
	/export function deskAlpha\([^)]*\): number \{\n\tif \(a\.style !== 'glass'\) return 1;\n\treturn Math\.max\(1 - a\.glass \/ (\d+), palette\.dark \? ([\d.]+) : ([\d.]+)\);/,
	'deskAlpha',
);
const tiles = match(
	themes,
	'themes.ts',
	/export function glassAlpha\([^)]*\): number \{\n\tconst alpha = 1 - a\.glass \/ (\d+);[\s\S]*?if \(a\.bg === 'solid'\) return alpha;\n\treturn Math\.max\(alpha, palette\.dark \? ([\d.]+) : ([\d.]+)\);/,
	'glassAlpha',
);
const deskBlur = match(
	themes,
	'themes.ts',
	/'--desk-blur': a\.style === 'glass' \? `\$\{Math\.round\(a\.blur \* ([\d.]+)\)\}px` : '0px'/,
	'--desk-blur',
);
const flat = match(
	themes,
	'themes.ts',
	/style: a\.glass === 0 && a\.blur === 0 \? 'flat' : 'glass'/,
	'globalLook (flach bei 0/0)',
);
void flat;
const look = read('web/src/routes/settings/appearance/+page.svelte');
const slideGlass = match(
	look,
	'appearance/+page.svelte',
	/draft\.glass = Math\.round\(\(([\d.]+) - ([\d.]+) \* v\) \/ (\d+)\) \* \3;/,
	'Regler Deckkraft → glass',
);
const slideBlur = match(
	look,
	'appearance/+page.svelte',
	/draft\.blur = Math\.round\(\(([\d.]+) \+ ([\d.]+) \* v\) \/ (\d+)\) \* \3;/,
	'Regler Deckkraft → blur',
);
const slideBack = match(
	look,
	'appearance/+page.svelte',
	/Math\.round\(\(([\d.]+) - glass\) \/ ([\d.]+) \/ (\d+)\) \* \3/,
	'Stellung des Reglers Deckkraft',
);
const GLASS = {
	glass: limit('glass'),
	blur: limit('blur'),
	defaultGlass: Number(defaults[1]),
	defaultBlur: Number(defaults[2]),
	deskDiv: Number(desk[1]),
	deskMinDark: Number(desk[2]),
	deskMinLight: Number(desk[3]),
	tileDiv: Number(tiles[1]),
	tileMinDark: Number(tiles[2]),
	tileMinLight: Number(tiles[3]),
	blurFactor: Number(deskBlur[1]),
	slideGlassBase: Number(slideGlass[1]),
	slideGlassPer: Number(slideGlass[2]),
	slideGlassStep: Number(slideGlass[3]),
	slideBlurBase: Number(slideBlur[1]),
	slideBlurPer: Number(slideBlur[2]),
	slideBlurStep: Number(slideBlur[3]),
	backBase: Number(slideBack[1]),
	backPer: Number(slideBack[2]),
	backStep: Number(slideBack[3]),
};

// ---------- Kotlin: Farben ----------
/** Kotlin-Float. */
const f = (x) => `${+x.toFixed(4)}f`;
const pct = (x) => `${+(x * 100).toFixed(2)} %`.replace('.', ',');
const hex = (v) => {
	let s = String(v).trim();
	if (/^#[0-9a-f]{3}$/i.test(s)) s = '#' + [...s.slice(1)].map((c) => c + c).join('');
	const m = s.match(/^#([0-9a-f]{6})$/i);
	if (m) return `Color(0xFF${m[1].toUpperCase()})`;
	const r = s.match(/^rgba?\((\d+),\s*(\d+),\s*(\d+)(?:,\s*([\d.]+))?\)$/);
	if (r) {
		const a = Math.round((r[4] === undefined ? 1 : Number(r[4])) * 255);
		const h = (n) => Number(n).toString(16).padStart(2, '0').toUpperCase();
		return `Color(0x${h(a)}${h(r[1])}${h(r[2])}${h(r[3])})`;
	}
	throw new Error(`keine Farbe: ${s}`);
};
const scheme = (name, p, accent, mode, dark) => `    val ${name} = TitanColors(
        dark = ${dark},
        bg = ${hex(p.bg)},
        surface = ${hex(p.surface)},
        header = ${hex(p.header)},
        border = ${hex(p.border)},
        text = ${hex(p.text)},
        muted = ${hex(p.muted)},
        track = ${hex(p.track)},
        chip = ${hex(p.chip)},
        accent = ${hex(accent)},
        onAccent = ${hex(onAccent(accent))},
        warnBg = ${hex(mode['warn-bg'])},
        warnBorder = ${hex(mode['warn-border'])},
        warnText = ${hex(mode['warn-text'])},
        errorBg = ${hex(mode['error-bg'])},
        errorBorder = ${hex(mode['error-border'])},
        errorText = ${hex(mode['error-text'])},
        okBg = ${hex(mode['ok-bg'])},
        okBorder = ${hex(mode['ok-border'])},
        okText = ${hex(mode['ok-text'])},
    )`;
const squares = Object.keys(root).filter((k) => k.startsWith('icon-square-'));
const camel = (s) => s.replace(/-([a-z0-9])/g, (_, c) => c.toUpperCase());

const colorsKt = `${HEADER}package ${KT_PKG}

import androidx.compose.runtime.Immutable
import androidx.compose.ui.graphics.Color

/** Theme-Farben wie die CSS-Variablen der Weboberfläche (--bg, --surface, …). */
@Immutable
class TitanColors(
    val dark: Boolean,
    val bg: Color,
    val surface: Color,
    val header: Color,
    val border: Color,
    val text: Color,
    val muted: Color,
    val track: Color,
    val chip: Color,
    val accent: Color,
    val onAccent: Color,
    val warnBg: Color,
    val warnBorder: Color,
    val warnText: Color,
    val errorBg: Color,
    val errorBorder: Color,
    val errorText: Color,
    val okBg: Color,
    val okBorder: Color,
    val okText: Color,
) {
    /** Statusfarben (in jedem Theme gleich). Nie ohne Text verwenden. */
    val statusOk: Color get() = StatusColors.ok
    val statusWarn: Color get() = StatusColors.warn
    val statusError: Color get() = StatusColors.error
    val statusInactive: Color get() = StatusColors.inactive

    // 1.68: iOS-Look (ios.css) und Glas (nordlicht.css) – Tönungen der Textfarbe.
    /** Zeilenfläche (--ios-row), ${pct(IOS.row)} der Textfarbe. */
    val iosRow: Color get() = text.copy(alpha = IosShares.ROW)
    /** Zeile unter dem Finger (--ios-row-hover), ${pct(IOS.rowHover)}. */
    val iosRowHover: Color get() = text.copy(alpha = IosShares.ROW_HOVER)
    /** Eingerückte Trennlinie (--ios-sep), ${pct(IOS.sep)}. */
    val iosSeparator: Color get() = text.copy(alpha = IosShares.SEPARATOR)
    /** Felder, Pillen-Knöpfe, gewähltes Segment (--ios-fill), ${pct(IOS.fill)}. */
    val iosFill: Color get() = text.copy(alpha = IosShares.FILL)
    /** … unter dem Finger (--ios-fill-hover), ${pct(IOS.fillHover)}. */
    val iosFillHover: Color get() = text.copy(alpha = IosShares.FILL_HOVER)
    /** Linie um Glasflächen (--nord-line), ${pct(NORD.line)} der Textfarbe. */
    val glassLine: Color get() = text.copy(alpha = TitanGlass.LINE)

    companion object {
${scheme('Graphit', graphit, accentDark, darkMode, true)}

${scheme('Hell', hell, accentLight, lightMode, false)}
    }
}

object StatusColors {
    val ok = ${hex(root['status-ok'])}
    val warn = ${hex(root['status-warn'])}
    val error = ${hex(root['status-error'])}
    val inactive = ${hex(root['status-inactive'])}
    val onWarn = ${hex(root['on-warn'])}
}

/** Farbige Symbol-Quadrate der Systemsteuerung (--icon-square-*), in jedem Theme gleich. */
object IconSquareColors {
${squares.map((k) => `    val ${camel(k.replace('icon-square-', ''))} = ${hex(root[k])}`).join('\n')}
    val on = ${hex(root['on-icon-square'])}
}

/** Anteile der Textfarbe im iOS-Look (ios.css, :root). */
object IosShares {
    const val ROW = ${f(IOS.row)}
    const val ROW_HOVER = ${f(IOS.rowHover)}
    const val SEPARATOR = ${f(IOS.sep)}
    const val FILL = ${f(IOS.fill)}
    const val FILL_HOVER = ${f(IOS.fillHover)}
}

/** QR-Code immer dunkel auf hell. */
object QrColors {
    val light = ${hex(root['qr-light'])}
    val dark = ${hex(root['qr-dark'])}
}
`;

// ---------- Kotlin: Maße ----------
const px = (v) => {
	const m = String(v).match(/^([\d.]+)px$/);
	if (!m) throw new Error(`keine px-Angabe: ${v}`);
	return Number(m[1]);
};
const rem = (v) => {
	const m = String(v).match(/^([\d.]+)rem$/);
	if (!m) throw new Error(`keine rem-Angabe: ${v}`);
	return Number(m[1]) * 16;
};
const num = (n) => (Number.isInteger(n) ? `${n}` : `${+n.toFixed(3)}`);
const ctl = px(root['radius-ctl']);
const calcOf = (v, base) => {
	const m = String(v).match(/^calc\(var\(--radius-ctl\) \* ([\d.]+)\)$/);
	if (!m) throw new Error(`unerwartet: ${v}`);
	return base * Number(m[1]);
};
const spaces = Object.keys(root).filter((k) => /^space-[\d-]+$/.test(k));
const texts = ['text-xs', 'text-sm', 'text-base', 'text-md', 'text-lg', 'text-xl'];
const dimensKt = `${HEADER}package ${KT_PKG}

import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp

/** Radien, Abstände und Schriftstufen wie in app.css (1rem = 16sp). */
object TitanDimens {
    val radiusTile = ${num(px(root['radius-tile']))}.dp
    val radiusCtl = ${num(ctl)}.dp
    val radiusSmall = ${num(calcOf(root['radius-small'], ctl))}.dp
    val radiusBar = ${num(calcOf(root['radius-bar'], ctl))}.dp
${spaces.map((k) => `    val ${camel(k.replace(/-(\d)-(\d)/, '-$1_$2'))} = ${num(px(root[k]))}.dp`).join('\n')}
    val pagePad = ${num(px(root['page-pad']))}.dp
    val gap = ${num(px(root['gap']))}.dp
    val tilePad = ${num(px(root['tile-pad']))}.dp
${texts.map((k) => `    val ${camel(k)} = ${num(rem(root[k]))}.sp`).join('\n')}

    // 1.68: iOS-Look (ios.css) und Glas (nordlicht.css), bei Radius-Skala 1.
    /** Gruppen, Karten und Blätter im iOS-Look (--ios-radius). */
    val radiusIos = ${num(IOS.radius)}.dp
    /**
     * --radius-tile, wie ios.css es setzt. [radiusTile] bleibt der Wert aus
     * app.css (${num(px(root['radius-tile']))}), damit sich bestehende Seiten erst mit dem Umbau ändern.
     */
    val radiusTileIos = ${num(IOS.radiusTile)}.dp
    /** Eingabefelder (.field). */
    val radiusField = ${num(IOS.field)}.dp
    /** Farbige Symbolkachel einer Zeile (.srow-ico) und ihr Radius. */
    val iosSymbolTile = ${num(IOS.symbolTile)}.dp
    val iosSymbolTileRadius = ${num(IOS.symbolTileRadius)}.dp
    /** Glasflächen der Handy-Seiten (--nord-radius). */
    val radiusGlass = ${num(NORD.radius)}.dp
}
`;

// ---------- Programmsymbole ----------
const icon = read('web/src/lib/desktop/DesktopIcon.svelte');
const grab = (name) => {
	const m = icon.match(new RegExp(`const ${name}[^=]*= \\{([\\s\\S]*?)\\n\\t\\};`));
	if (!m) throw new Error(`DesktopIcon.svelte: ${name} fehlt`);
	return Function(`return {${m[1].replace(/^\s*\/\/.*$/gm, '')}}`)();
};
const GLYPHS = grab('GLYPHS');
const GRADIENTS = grab('GRADIENTS');
// 1.42 (§127): Im Web zeichnen die Programme Phosphor-Symbole (fill), weiß
// auf dem Verlauf, auf „grey“ dunkel; nur der Agent behält sein Symbol
// (GLYPHS). Die App bekommt dieselben, dazu Fotos und Glocke aus Phosphor.
const phosphorSrc = read('web/src/lib/components/phosphor.gen.ts');
const literal = (name) =>
	JSON.parse(
		match(
			phosphorSrc,
			'phosphor.gen.ts',
			new RegExp(`export const ${name}: [^=]+= (\\{.*\\});\\n`),
			name,
		)[1],
	);
const PHOSPHOR_GLYPHS = literal('PHOSPHOR_GLYPHS');
const PHOSPHOR = literal('PHOSPHOR');
const appGlyphs = [
	...new Set(
		[...read('web/src/lib/desktop/apps.ts').matchAll(/\n\t\tglyph: '([\w-]+)',/g)].map((m) => m[1]),
	),
];
if (appGlyphs.length < 10) throw new Error('apps.ts: Programmsymbole nicht gefunden');
/** Phosphor-Symbole (Inhalt eines <svg viewBox="0 0 256 256">) je Name. */
const PH = {};
for (const g of appGlyphs) {
	if (GLYPHS[g]) continue;
	if (!PHOSPHOR_GLYPHS[g])
		throw new Error(`apps.ts: Symbol ${g} weder in GLYPHS noch in PHOSPHOR_GLYPHS`);
	PH[g] = PHOSPHOR_GLYPHS[g];
}
for (const [g, svg] of Object.entries(PHOSPHOR_GLYPHS)) if (!GLYPHS[g]) PH[g] ??= svg;
for (const [g, ph] of [
	['photos', 'photo'],
	['bell', 'bell'],
]) {
	if (!PHOSPHOR[ph]?.fill) throw new Error(`phosphor.gen.ts: PHOSPHOR.${ph} fehlt`);
	PH[g] = PHOSPHOR[ph].fill;
}
// Größen wie DesktopIcon: eigene Symbole 0,58 des Quadrats (Raster 24),
// Phosphor 0,6 (Raster 256). Die App zeichnet jedes Symbol auf 0,58; die
// Phosphor-Symbole sind deshalb um 0,6/0,58 um die Mitte vergrößert.
const ownScale = Number(
	match(
		icon,
		'DesktopIcon.svelte',
		/GLYPHS\[glyph\]\}\s*<svg width=\{size \* ([\d.]+)\}[^>]*viewBox="0 0 24 24"/,
		'Größe GLYPHS',
	)[1],
);
const phMatch = match(
	icon,
	'DesktopIcon.svelte',
	/PHOSPHOR_GLYPHS\[glyph\]\}\s*<svg width=\{size \* ([\d.]+)\}[^>]*viewBox="0 0 (\d+) \2"/,
	'Größe PHOSPHOR_GLYPHS',
);
const phScale = Number(phMatch[1]) / ownScale;
const phGrid = Number(phMatch[2]);
const lightInk = match(
	icon,
	'DesktopIcon.svelte',
	/\.icon\.light \{\s*color: (#[0-9a-f]{6});/i,
	'.icon.light',
)[1];
const lightGradient = match(
	icon,
	'DesktopIcon.svelte',
	/class:light=\{gradient === '(\w+)'\}/,
	'class:light',
)[1];
const dated = match(
	icon,
	'DesktopIcon.svelte',
	/\{#if glyph === '(\w+)'\}\s*<span class="day"/,
	'Datumssymbol',
)[1];
// Reihenfolge: Programme aus apps.ts, dann die übrigen Phosphor-Symbole, Fotos, Glocke.
const glyphNames = [...new Set([...appGlyphs, ...Object.keys(PH), ...Object.keys(GLYPHS)])];
// Die App fragt Symbole über ihren Namen ab: kein bisheriger Name darf fehlen.
{
	const old = join(KT_DIR, 'ProgramGlyphs.kt');
	if (existsSync(old)) {
		const m = readFileSync(old, 'utf8').match(/val names: List<String> = listOf\(([^)]*)\)/);
		const before = m ? [...m[1].matchAll(/"([^"]+)"/g)].map((x) => x[1]) : [];
		const lost = before.filter((x) => !glyphNames.includes(x));
		if (lost.length) throw new Error(`ProgramGlyphs: Namen fielen weg: ${lost.join(', ')}`);
	}
}

const attrs = (s) =>
	Object.fromEntries([...s.matchAll(/([a-z-]+)="([^"]*)"/g)].map((m) => [m[1], m[2]]));
const n = (v, d = 0) => (v === undefined ? d : Number(v));
function rectPath(a) {
	const x = n(a.x),
		y = n(a.y),
		w = n(a.width),
		h = n(a.height);
	let rx = a.rx !== undefined ? n(a.rx) : n(a.ry);
	let ry = a.ry !== undefined ? n(a.ry) : rx;
	rx = Math.min(rx, w / 2);
	ry = Math.min(ry, h / 2);
	if (!rx) return `M${x} ${y}h${w}v${h}h${-w}Z`;
	return `M${x + rx} ${y}H${x + w - rx}A${rx} ${ry} 0 0 1 ${x + w} ${y + ry}V${y + h - ry}A${rx} ${ry} 0 0 1 ${x + w - rx} ${y + h}H${x + rx}A${rx} ${ry} 0 0 1 ${x} ${y + h - ry}V${y + ry}A${rx} ${ry} 0 0 1 ${x + rx} ${y}Z`;
}
function circlePath(a) {
	const cx = n(a.cx),
		cy = n(a.cy),
		r = n(a.r);
	return `M${cx - r} ${cy}A${r} ${r} 0 1 0 ${cx + r} ${cy}A${r} ${r} 0 1 0 ${cx - r} ${cy}Z`;
}
const fmt = (d) => d.replace(/-?\d*\.\d+|-?\d+/g, (x) => `${+Number(x).toFixed(4)}`);
/** Farbe eines Attributs: var(--c) ist die dunklere Verlaufsfarbe, #fff weiß, sonst die feste Farbe. */
function ink(v) {
	if (v === undefined || v === 'none') return null;
	if (v === 'var(--c)') return 'c';
	if (v === '#fff' || v === '#ffffff') return 'Color.White';
	if (/^#[0-9a-f]{6}$/i.test(v)) return hex(v);
	throw new Error(`unbekannte Farbe im Symbol: ${v}`);
}
function layers(svg) {
	const out = [];
	for (const m of svg.matchAll(/<(path|rect|circle)\s([^>]*?)\/?>/g)) {
		const a = attrs(m[2]);
		const d = m[1] === 'path' ? a.d : m[1] === 'rect' ? rectPath(a) : circlePath(a);
		// SVG füllt ohne fill-Angabe schwarz; die offenen Linien mit Strich füllen nichts.
		const fill = a.fill === undefined ? (a.stroke ? null : 'Color.Black') : ink(a.fill);
		out.push({
			d: fmt(d),
			fill,
			fillAlpha: n(a['fill-opacity'], 1),
			stroke: ink(a.stroke),
			strokeAlpha: n(a['stroke-opacity'], 1),
			strokeWidth: n(a['stroke-width'], 1),
			cap:
				{ round: 'StrokeCap.Round', square: 'StrokeCap.Square' }[a['stroke-linecap']] ??
				'StrokeCap.Butt',
			join:
				{ round: 'StrokeJoin.Round', bevel: 'StrokeJoin.Bevel' }[a['stroke-linejoin']] ??
				'StrokeJoin.Miter',
		});
	}
	return out;
}
const ownFns = Object.entries(GLYPHS).map(([name, svg]) => {
	const body = layers(svg)
		.map(
			(l) => `        addPath(
            pathData = addPathNodes("${l.d}"),
            fill = ${l.fill ? `SolidColor(${l.fill})` : 'null'},
            fillAlpha = ${f(l.fillAlpha)},
            stroke = ${l.stroke ? `SolidColor(${l.stroke})` : 'null'},
            strokeAlpha = ${f(l.strokeAlpha)},
            strokeLineWidth = ${f(l.strokeWidth)},
            strokeLineCap = ${l.cap},
            strokeLineJoin = ${l.join},
        )`,
		)
		.join('\n');
	return `    private fun ${camel(name)}(c: Color): ImageVector = ImageVector.Builder("${name}", 24.dp, 24.dp, 24f, 24f).apply {
${body}
    }.build()`;
});
/** Pfade eines Phosphor-Symbols; Phosphor füllt mit currentColor. */
function phosphorPaths(name, svg) {
	const rest = svg.replace(/<path d="[^"]*"\/>/g, '').trim();
	if (rest) throw new Error(`Phosphor ${name}: unerwartet ${rest.slice(0, 60)}`);
	return [...svg.matchAll(/<path d="([^"]*)"\/>/g)].map((m) => m[1]);
}
const phFns = Object.entries(PH).map(([name, svg]) => {
	const body = phosphorPaths(name, svg)
		.map((d) => `            addPath(pathData = addPathNodes("${d}"), fill = SolidColor(ink))`)
		.join('\n');
	const mid = f(phGrid / 2);
	return `    private fun ${camel(name)}(ink: Color): ImageVector = ImageVector.Builder("${name}", 24.dp, 24.dp, ${f(phGrid)}, ${f(phGrid)}).apply {
        addGroup(pivotX = ${mid}, pivotY = ${mid}, scaleX = PHOSPHOR_SCALE, scaleY = PHOSPHOR_SCALE)
${body}
        clearGroup()
    }.build()`;
});
const glyphsKt = `${HEADER}package ${KT_PKG}

import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.StrokeJoin
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.graphics.vector.addPathNodes
import androidx.compose.ui.unit.dp

/**
 * Programmsymbole wie am Arbeitsplatz (DesktopIcon.svelte): seit 1.42 die
 * Phosphor-Symbole (fill, MIT) des Webs, weiß auf dem Verlauf, auf dem
 * Verlauf „${lightGradient}“ dunkel; der Agent mit eigenem Symbol, Einzelheiten in
 * der dunkleren Verlaufsfarbe [c]. Jedes Symbol wird wie bisher auf ${num(ownScale)} der
 * Kachel gezeichnet; die Phosphor-Symbole sind darin so groß wie im Web
 * (${num(Number(phMatch[1]))} der Kachel).
 */
object ProgramGlyphs {
    val names: List<String> = listOf(${glyphNames.map((k) => `"${k}"`).join(', ')})

    /** Symbole aus Phosphor (die übrigen sind eigene Zeichnungen). */
    val phosphor: Set<String> = setOf(${Object.keys(PH)
			.map((k) => `"${k}"`)
			.join(', ')})

    /** Das Web zeichnet bei diesem Symbol Wochentag und Tag statt des Symbols. */
    const val DATED = "${dated}"

    /** Farbe der Phosphor-Symbole auf dem hellen Verlauf „${lightGradient}“. */
    val lightInk = ${hex(lightInk)}

    /** Vergrößerung der Phosphor-Symbole (${num(Number(phMatch[1]))} / ${num(ownScale)}). */
    const val PHOSPHOR_SCALE = ${f(phScale)}

    /** Symbol zum Verlauf mit der dunkleren Farbe [c]; „${lightGradient}“ erkennt es an [c]. */
    fun vector(name: String, c: Color): ImageVector? =
        vector(name, c, light = c == ProgramGradients.of("${lightGradient}").second)

    /** Symbol; [light] für den hellen Verlauf „${lightGradient}“ (dunkle Phosphor-Symbole). */
    fun vector(name: String, c: Color, light: Boolean): ImageVector? {
        val ink = if (light) lightInk else Color.White
        return when (name) {
${glyphNames.map((k) => `            "${k}" -> ${camel(k)}(${GLYPHS[k] ? 'c' : 'ink'})`).join('\n')}
            else -> null
        }
    }

${[...ownFns, ...phFns].join('\n\n')}
}

/** Verläufe der Programmsymbole (GRADIENTS): hell oben links, dunkel unten rechts. */
object ProgramGradients {
    val all: Map<String, Pair<Color, Color>> = mapOf(
${Object.entries(GRADIENTS)
	.map(([k, [a, c]]) => `        "${k}" to (${hex(a)} to ${hex(c)}),`)
	.join('\n')}
    )

    fun of(name: String): Pair<Color, Color> = all[name] ?: all.getValue("blue")
}
`;

// ---------- Schrift ----------
// --font-sans/--font-mono nennen IBM Plex; das Web lädt die Schnitte aus
// @fontsource (web/src/routes/+layout.svelte). Android liest kein WOFF; WOFF 1
// enthält die Tabellen der Schrift unverändert (zlib), daraus wird wieder TTF.
const sans = root['font-sans'].match(/'([^']+)'/)[1];
const mono = root['font-mono'].match(/'([^']+)'/)[1];
const layout = read('web/src/routes/+layout.svelte');
const used = (family) =>
	[...layout.matchAll(new RegExp(`@fontsource/${family}/latin-(\\d+)\\.css`, 'g'))]
		.map((m) => Number(m[1]))
		.sort();
function woffToTtf(buf) {
	if (buf.toString('latin1', 0, 4) !== 'wOFF') throw new Error('kein WOFF 1');
	const flavor = buf.readUInt32BE(4);
	const count = buf.readUInt16BE(12);
	const tables = [];
	for (let i = 0; i < count; i++) {
		const o = 44 + i * 20;
		const tag = buf.toString('latin1', o, o + 4);
		const off = buf.readUInt32BE(o + 4),
			comp = buf.readUInt32BE(o + 8),
			orig = buf.readUInt32BE(o + 12);
		const raw = buf.subarray(off, off + comp);
		const data = comp < orig ? inflateSync(raw) : Buffer.from(raw);
		if (data.length !== orig) throw new Error(`Tabelle ${tag}: Länge passt nicht`);
		tables.push({ tag, data, sum: buf.readUInt32BE(o + 16) });
	}
	tables.sort((a, b) => (a.tag < b.tag ? -1 : 1));
	let pow = 1;
	while (pow * 2 <= count) pow *= 2;
	const head = Buffer.alloc(12 + 16 * count);
	head.writeUInt32BE(flavor, 0);
	head.writeUInt16BE(count, 4);
	head.writeUInt16BE(pow * 16, 6);
	head.writeUInt16BE(Math.log2(pow), 8);
	head.writeUInt16BE(count * 16 - pow * 16, 10);
	const parts = [head];
	let offset = head.length;
	tables.forEach((t, i) => {
		const r = 12 + i * 16;
		head.write(t.tag, r, 'latin1');
		head.writeUInt32BE(t.sum, r + 4);
		head.writeUInt32BE(offset, r + 8);
		head.writeUInt32BE(t.data.length, r + 12);
		const pad = (4 - (t.data.length % 4)) % 4;
		parts.push(t.data, Buffer.alloc(pad));
		t.offset = offset;
		offset += t.data.length + pad;
	});
	const out = Buffer.concat(parts);
	// checkSumAdjustment im head neu, da Reihenfolge und Abstände neu sind.
	const h = tables.find((t) => t.tag === 'head');
	if (h) {
		out.writeUInt32BE(0, h.offset + 8);
		let sum = 0;
		for (let i = 0; i < out.length; i += 4) sum = (sum + out.readUInt32BE(i)) >>> 0;
		out.writeUInt32BE((0xb1b0afba - sum) >>> 0, h.offset + 8);
	}
	return out;
}
mkdirSync(FONT_DIR, { recursive: true });
const fonts = [];
for (const [family, kind] of [
	[sans, 'sans'],
	[mono, 'mono'],
]) {
	const pkg = family.toLowerCase().replace(/ /g, '-');
	const dir = join(repo, 'web/node_modules/@fontsource', pkg);
	if (!existsSync(dir)) throw new Error(`${dir} fehlt – zuerst im Ordner web „npm ci“`);
	const version = JSON.parse(readFileSync(join(dir, 'package.json'), 'utf8')).version;
	for (const w of used(pkg)) {
		const ttf = woffToTtf(readFileSync(join(dir, `files/${pkg}-latin-${w}-normal.woff`)));
		const res = `${pkg.replace(/-/g, '_')}_${w}`;
		writeFileSync(join(FONT_DIR, `${res}.ttf`), ttf);
		fonts.push({ kind, res, weight: w, family, version });
	}
	mkdirSync(join(target, 'licenses'), { recursive: true });
	writeFileSync(join(target, `licenses/${pkg}-OFL.txt`), readFileSync(join(dir, 'LICENSE')));
}
const fontsKt = `${HEADER}package ${KT_PKG}

import androidx.compose.ui.text.font.Font
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import io.github.ra5on.titanos.ui.R

/**
 * Schrift wie im Web: --font-sans „${sans}“, --font-mono „${mono}“, dieselben
 * Schnitte wie web/src/routes/+layout.svelte (@fontsource ${fonts[0].version}, OFL-1.1).
 */
object TitanFonts {
    val sans = FontFamily(
${fonts
	.filter((x) => x.kind === 'sans')
	.map((x) => `        Font(R.font.${x.res}, FontWeight(${x.weight})),`)
	.join('\n')}
    )
    val mono = FontFamily(
${fonts
	.filter((x) => x.kind === 'mono')
	.map((x) => `        Font(R.font.${x.res}, FontWeight(${x.weight})),`)
	.join('\n')}
    )
}
`;

// ---------- Kotlin: Glas (1.68) ----------
const glassKt = `${HEADER}package ${KT_PKG}

import androidx.compose.ui.graphics.Color
import kotlin.math.max
import kotlin.math.roundToInt

/**
 * Glas wie im Web 1.67 (Darstellung › Transparenz und Deckkraft): Werte und
 * Formeln aus themes.ts, nordlicht.css, nordlicht-phone.css und ios.css.
 * [glass] ist die gespeicherte Transparenz (${GLASS.glass.min}–${GLASS.glass.max}), [blur] die Unschärfe
 * (${GLASS.blur.min}–${GLASS.blur.max}) aus \`/preferences › appearance\`. Beide 0 heißt „Transparenz aus“
 * (feste Flächen, globalLook in themes.ts).
 */
object TitanGlass {
    // themes.ts: LIMITS und Werkseinstellung (Schalter „Transparenz“ an).
    const val GLASS_MIN = ${GLASS.glass.min}
    const val GLASS_MAX = ${GLASS.glass.max}
    const val GLASS_STEP = ${GLASS.glass.step}
    const val BLUR_MIN = ${GLASS.blur.min}
    const val BLUR_MAX = ${GLASS.blur.max}
    const val BLUR_STEP = ${GLASS.blur.step}
    const val DEFAULT_GLASS = ${GLASS.defaultGlass}
    const val DEFAULT_BLUR = ${GLASS.defaultBlur}

    // nordlicht.css: --nord-chrome, --nord-line, --nord-blur.
    /** Dunkler Glaston aller Flächen einer Handy-Seite (--nord-chrome ohne Deckkraft). */
    val darkTone = ${hex(NORD.tone)}
    /** Mindestdeckkraft des dunklen Glastons. */
    const val DARK_TONE_MIN_ALPHA = ${f(NORD.toneMin)}
    /** Deckkraft des dunklen Glastons, wenn keine Darstellung gesetzt ist (--desk-alpha fehlt). */
    const val DARK_TONE_DEFAULT_ALPHA = ${f(NORD.toneDefault)}
    /** Linien um Glasflächen: Anteil der Textfarbe (--nord-line). */
    const val LINE = ${f(NORD.line)}
    /** Unschärfe, wenn keine Darstellung gesetzt ist (--desk-blur fehlt), in px = dp. */
    const val DEFAULT_BLUR_PX = ${f(NORD.blurDefault)}
    /** Sättigung hinter dem Glas (saturate). */
    const val SATURATION = ${f(NORD.saturation)}
    /** Feste Fläche statt des dunklen Glases bei „Transparenz reduzieren“ oder „mehr Kontrast“ (nordlicht-phone.css). */
    val reducedDarkTone = ${hex(NORD.reducedTone)}

    // ios.css: Glas der Handy-Seiten.
    /** Helles Theme: die Fläche (--surface) zu diesem Anteil (--phone-glass). */
    const val LIGHT_SURFACE_ALPHA = ${f(IOS.lightGlass)}
    /** Knopf unter dem Finger auf dem Glas: Anteil der Textfarbe über --phone-glass. */
    const val GLASS_HOVER = ${f(IOS.glassHover)}

    // themes.ts: Faktoren der Formeln.
    /** --desk-blur = round(blur × ${num(GLASS.blurFactor)}) px. */
    const val BLUR_FACTOR = ${f(GLASS.blurFactor)}

    /** Transparenz aus: beide Werte 0 (themes.ts, globalLook). */
    fun isFlat(glass: Int, blur: Int): Boolean = glass == 0 && blur == 0

    /**
     * Deckkraft des eigenen Glases (deskAlpha in themes.ts): Menüs, Leisten,
     * Handy-Seiten. Bei „Transparenz aus“ 1.
     */
    fun deskAlpha(glass: Int, blur: Int, dark: Boolean): Float =
        if (isFlat(glass, blur)) 1f else max(1f - glass / ${f(GLASS.deskDiv)}, if (dark) ${f(GLASS.deskMinDark)} else ${f(GLASS.deskMinLight)})

    /**
     * Deckkraft der Kacheln (glassAlpha in themes.ts); auf einfarbigem
     * Hintergrund ohne Untergrenze.
     */
    fun tileAlpha(glass: Int, dark: Boolean, solidBackground: Boolean = false): Float {
        val alpha = 1f - glass / ${f(GLASS.tileDiv)}
        return if (solidBackground) alpha else max(alpha, if (dark) ${f(GLASS.tileMinDark)} else ${f(GLASS.tileMinLight)})
    }

    /** Unschärfe hinter dem Glas in dp (--desk-blur); 0 bei „Transparenz aus“. */
    fun blurDp(glass: Int, blur: Int): Int = if (isFlat(glass, blur)) 0 else (blur * BLUR_FACTOR).roundToInt()

    /** Deckkraft des dunklen Glastons: max(${num(NORD.toneMin)}; deskAlpha). */
    fun darkToneAlpha(glass: Int, blur: Int): Float = max(DARK_TONE_MIN_ALPHA, deskAlpha(glass, blur, dark = true))

    /**
     * Der eine Glaston aller Flächen oben auf einer Handy-Seite (ios.css
     * --phone-glass): dunkel [darkTone], hell die Fläche zu ${pct(IOS.lightGlass)}. [reduced] für
     * „Transparenz reduzieren“ oder „mehr Kontrast“ des Systems. Bei
     * „Transparenz aus“ gibt es kein Glas: die feste Fläche (--surface).
     */
    fun pageGlass(colors: TitanColors, glass: Int, blur: Int, reduced: Boolean = false): Color = when {
        isFlat(glass, blur) -> colors.surface
        colors.dark && reduced -> reducedDarkTone
        colors.dark -> darkTone.copy(alpha = darkToneAlpha(glass, blur))
        reduced -> colors.surface
        else -> colors.surface.copy(alpha = LIGHT_SURFACE_ALPHA)
    }

    /**
     * Regler „Deckkraft“ (0 durchsichtig … 100 deckend) wie unter Darstellung
     * im Web: setzt Transparenz und Unschärfe.
     */
    fun fromOpacity(value: Int): Pair<Int, Int> {
        val v = value.coerceIn(0, 100)
        val glass = ((${f(GLASS.slideGlassBase)} - ${f(GLASS.slideGlassPer)} * v) / ${GLASS.slideGlassStep}).roundToInt() * ${GLASS.slideGlassStep}
        val blur = ((${f(GLASS.slideBlurBase)} + ${f(GLASS.slideBlurPer)} * v) / ${GLASS.slideBlurStep}).roundToInt() * ${GLASS.slideBlurStep}
        return glass.coerceIn(GLASS_MIN, GLASS_MAX) to blur.coerceIn(BLUR_MIN, BLUR_MAX)
    }

    /** Stellung des Reglers „Deckkraft“ zur gespeicherten Transparenz. */
    fun opacityOf(glass: Int): Int =
        (((${f(GLASS.backBase)} - glass) / ${f(GLASS.backPer)} / ${GLASS.backStep}).roundToInt() * ${GLASS.backStep}).coerceIn(0, 100)
}
`;

// Phosphor (MIT) liegt der App bei wie die Schrift.
{
	const lic = join(repo, 'web/node_modules/@phosphor-icons/core/LICENSE');
	if (!existsSync(lic)) throw new Error(`${lic} fehlt – zuerst im Ordner web „npm ci“`);
	mkdirSync(join(target, 'licenses'), { recursive: true });
	writeFileSync(join(target, 'licenses/phosphor-icons-MIT.txt'), readFileSync(lic));
}

mkdirSync(KT_DIR, { recursive: true });
writeFileSync(join(KT_DIR, 'TitanGlass.kt'), glassKt);
writeFileSync(join(KT_DIR, 'TitanColors.kt'), colorsKt);
writeFileSync(join(KT_DIR, 'TitanDimens.kt'), dimensKt);
writeFileSync(join(KT_DIR, 'ProgramGlyphs.kt'), glyphsKt);
writeFileSync(join(KT_DIR, 'TitanFonts.kt'), fontsKt);
console.log(
	`geschrieben: ${KT_DIR} (Farben, Maße, Glas, ${glyphNames.length} Symbole, davon ${Object.keys(PH).length} aus Phosphor, ${Object.keys(GRADIENTS).length} Verläufe), ` +
		`${fonts.length} Schriftschnitte in ${FONT_DIR}`,
);
