// Themes, accents and the appearance settings of an account.
// Values follow docs/design/Appearance.dc.html. The identifiers (graphit,
// blau, kompakt, …) are part of the exported theme files; do not rename them.

import {
	contrast,
	darkenFor,
	isHex,
	rotateHue,
	saturate,
	shade,
	withAlpha,
	type Hex,
} from './color.ts';
import { defaultNav, sanitizeNav, type NavPrefs } from '../navigation.ts';

export type Palette = {
	bg: Hex;
	surface: Hex;
	header: Hex;
	border: Hex;
	text: Hex;
	muted: Hex;
	track: Hex;
	chip: Hex;
	dark: boolean;
};

export const THEMES = {
	graphit: {
		bg: '#0E1114',
		surface: '#161A1F',
		header: '#12161A',
		border: '#232A31',
		text: '#E6E9ED',
		muted: '#9AA3AD',
		track: '#232A31',
		chip: '#1E252C',
		dark: true,
	},
	schwarz: {
		bg: '#000000',
		surface: '#0E0E0F',
		header: '#080808',
		border: '#242426',
		text: '#EDEDED',
		muted: '#A3A3A9',
		track: '#1F1F22',
		chip: '#1A1A1C',
		dark: true,
	},
	mitternacht: {
		bg: '#0A0F1E',
		surface: '#111933',
		header: '#0D1428',
		border: '#232D4D',
		text: '#E6EAF5',
		muted: '#9DA7C6',
		track: '#232D4D',
		chip: '#1A2442',
		dark: true,
	},
	hell: {
		bg: '#F3F4F6',
		surface: '#FFFFFF',
		header: '#FFFFFF',
		border: '#DCE0E5',
		text: '#14181D',
		muted: '#56606B',
		track: '#E3E7EC',
		chip: '#EAEDF1',
		dark: false,
	},
} satisfies Record<string, Palette>;

export const THEME_IDS = ['graphit', 'schwarz', 'mitternacht', 'hell', 'auto', 'eigen'] as const;
export type ThemeId = (typeof THEME_IDS)[number];

/** Accent colors; `dark` is the variant for light themes (contrast at least 3:1). */
export const ACCENTS = {
	blau: { hex: '#6CB6FF', dark: '#1F6FC4' },
	gruen: { hex: '#4CC38A', dark: '#1E7A4E' },
	tuerkis: { hex: '#3FCFC7', dark: '#127A75' },
	violett: { hex: '#B49CFF', dark: '#6247C9' },
	kupfer: { hex: '#E0895A', dark: '#A8521F' },
	rose: { hex: '#F28CB0', dark: '#B33A68' },
} satisfies Record<string, { hex: Hex; dark: Hex }>;

export const ACCENT_IDS = ['blau', 'gruen', 'tuerkis', 'violett', 'kupfer', 'rose'] as const;
export type AccentId = (typeof ACCENT_IDS)[number] | 'custom';

export const SURFACE_STYLES = ['flat', 'glass', 'outline'] as const;
export type SurfaceStyle = (typeof SURFACE_STYLES)[number];

export const BACKGROUNDS = ['solid', 'shapes', 'image'] as const;
export type Background = (typeof BACKGROUNDS)[number];

export const DENSITIES = ['normal', 'kompakt'] as const;
export type Density = (typeof DENSITIES)[number];

export type CustomColors = { bg: Hex; surface: Hex; header: Hex; text: Hex; border: Hex };

/**
 * Optional effects (Settings › Appearance › Effects). `enabled` is the main
 * switch; the others only count while it is on. Movement always stops for
 * `prefers-reduced-motion`, whatever is set here.
 */
export type Effects = {
	enabled: boolean;
	/** Lift, press and snap feedback on the desktop. */
	interaction: 'off' | 'subtle' | 'expressive';
	/** Content fades over when the page changes; header and navigation stay. */
	transitions: boolean;
	/** Placeholder bars instead of "Loading…" while a page fetches its data. */
	skeleton: boolean;
	/** Small movements: pressed buttons, opening dialogs and menus, busy bars. */
	micro: boolean;
	/** Warnings and errors pulse gently (they always say so in text as well). */
	pulse: boolean;
	/** Accent as a gradient of two neighbouring hues instead of one color. */
	gradient: boolean;
	/** Drawings on pages that have nothing to show yet. */
	illustrations: boolean;
	/** "?" opens a list of the keyboard shortcuts. */
	shortcuts: boolean;
};

export const EFFECT_IDS = [
	'transitions',
	'skeleton',
	'micro',
	'pulse',
	'gradient',
	'illustrations',
	'shortcuts',
] as const;
export type EffectId = (typeof EFFECT_IDS)[number];

/**
 * Pop-up surfaces (Settings › Appearance › Menus and windows). With `own`
 * off they follow the tiles; with it on they use their own glass values.
 * Only used with the glass style; flat and outline stay opaque.
 */
export type FloatingSurface = {
	own: boolean;
	/** Transparency in percent, 0–90 (limited like tiles, see floatingAlpha). */
	glass: number;
	/** Blur in px, 0–40. */
	blur: number;
	/** Shine edge in percent, 0–60. */
	shine: number;
};

/**
 * How a bar looks with the glass style: like the tiles (their transparency
 * and blur), opaque, or with own values. Flat and outline keep bars opaque.
 */
export const BAR_MODES = ['tiles', 'opaque', 'own'] as const;
export type BarMode = (typeof BAR_MODES)[number];

/**
 * Header and status bar (`bars`) and the side navigation (`sidebar`).
 * `own` mirrors `mode === 'own'` so that older app versions, which only know
 * `own`, still read the bars correctly.
 */
export type BarSurface = FloatingSurface & { mode: BarMode };

export type DialogSurface = FloatingSurface & {
	/** Dimming of the page behind a dialog in percent, 0–90; also without own values. */
	dim: number;
};

export const DESKTOP_PROFILES = ['custom', 'nordlicht', 'klar', 'kompakt'] as const;
export type DesktopProfile = (typeof DESKTOP_PROFILES)[number];

/**
 * The stored appearance. Since §132 (29.11.2026) `desktopProfile`, `custom`,
 * the dark variants of `theme`, `shine`, `rTile`, `rCtl`, `glow`, `glowColor`,
 * `saturation`, the own values of `menus`/`dialogs` and `dialogs.dim` are
 * still read and kept for older versions, but no longer applied
 * (`accountLook`).
 */
export type Appearance = {
	desktopProfile: DesktopProfile;
	theme: ThemeId;
	accent: AccentId;
	customAccent: Hex;
	style: SurfaceStyle;
	/** Transparency of glass surfaces in percent, 0–90. */
	glass: number;
	/** Blur behind glass surfaces in px, 0–40. */
	blur: number;
	/** Strength of the bright top edge of glass surfaces in percent, 0–60. */
	shine: number;
	/** Corner radius of tiles and windows in px, 0–32. */
	rTile: number;
	/** Corner radius of buttons, fields and menus in px, 0–22. */
	rCtl: number;
	/** Font size in percent, 90–150. */
	font: number;
	density: Density;
	bg: Background;
	/** Darkening of the background image in percent, 0–80. */
	dim: number;
	/** Changes whenever a new background image is uploaded; 0 = none uploaded. */
	bgVersion: number;
	custom: CustomColors;
	/** Glow around tiles in percent, 0–100; 0 = none. */
	glow: number;
	/** Color of the glow; empty = the accent color. */
	glowColor: Hex | '';
	/** Whether bars, rings and histories move smoothly to new values. */
	motion: boolean;
	/** Length of that movement in ms, 150–1000. */
	duration: number;
	fx: Effects;
	/** Menus: account menu, dropdowns, context menus, mobile navigation, palette, bell, terminal "+". */
	menus: FloatingSurface;
	/** Dialogs (Dialog.svelte) and the dimming behind them. */
	dialogs: DialogSurface;
	/**
	 * PLAN 65: header and status bar of the classic frame, gone since 0.62.
	 * Kept as stored, so that older versions sharing /config read them.
	 */
	bars: BarSurface;
	/** PLAN 65: the side navigation of the classic frame; kept as stored, like `bars`. */
	sidebar: BarSurface;
	/** PLAN 65: tabs of the classic navigation; kept as stored, like `bars`. */
	nav: NavPrefs;
	/**
	 * Colour strength in percent, 50–150 (PLAN 64, Settings › Appearance):
	 * saturation of the accent and of the desktop's wallpaper. Optional in
	 * stored settings (100 when missing); older versions ignore it.
	 */
	saturation: number;
};

export const LIMITS = {
	glass: { min: 0, max: 90, step: 5 },
	blur: { min: 0, max: 40, step: 2 },
	shine: { min: 0, max: 60, step: 5 },
	rTile: { min: 0, max: 32, step: 2 },
	rCtl: { min: 0, max: 22, step: 1 },
	font: { min: 90, max: 150, step: 5 },
	dim: { min: 0, max: 80, step: 5 },
	glow: { min: 0, max: 100, step: 5 },
	duration: { min: 150, max: 1000, step: 50 },
	dialogDim: { min: 0, max: 90, step: 5 },
	saturation: { min: 50, max: 150, step: 5 },
} as const;

/**
 * Menus and dialogs that follow the tiles stay at least this opaque: they
 * lie over text, not only over the background (the rule before 0.36.0).
 */
// 1.42 (§127): 0.85 instead of 0.7 – with the windows on glass, menus lay
// over text that still read through them.
export const FLOATING_INHERIT_MIN = 0.85;

export function defaultAppearance(): Appearance {
	return {
		desktopProfile: 'custom',
		theme: 'graphit',
		accent: 'blau',
		customAccent: '#E5B92E',
		style: 'glass',
		glass: 45,
		blur: 18,
		shine: 20,
		rTile: 14,
		rCtl: 10,
		font: 100,
		density: 'normal',
		bg: 'shapes',
		dim: 30,
		bgVersion: 0,
		custom: {
			bg: '#101418',
			surface: '#1A2027',
			header: '#13181D',
			text: '#ECEFF3',
			border: '#2A333D',
		},
		glow: 0,
		glowColor: '',
		motion: true,
		duration: 450,
		fx: defaultEffects(),
		menus: defaultFloating(),
		dialogs: { ...defaultFloating(), dim: 70 },
		bars: defaultBar('opaque'),
		sidebar: defaultBar('tiles'),
		nav: defaultNav(),
		saturation: 100,
	};
}

/** Values a pop-up surface starts with; `own` off means "like the tiles". */
export function defaultFloating(): FloatingSurface {
	return { own: false, glass: 30, blur: 24, shine: 20 };
}

function sanitizeFloating(input: unknown): FloatingSurface {
	const d = defaultFloating();
	const v = (typeof input === 'object' && input !== null ? input : {}) as Record<string, unknown>;
	return {
		own: typeof v.own === 'boolean' ? v.own : d.own,
		glass: inRange(v.glass, LIMITS.glass, d.glass),
		blur: inRange(v.blur, LIMITS.blur, d.blur),
		shine: inRange(v.shine, LIMITS.shine, d.shine),
	};
}

/** Values a bar starts with in the given mode. */
export function defaultBar(mode: BarMode): BarSurface {
	return { ...defaultFloating(), own: mode === 'own', mode };
}

/**
 * A bar's settings. Without a valid `mode` (stored before it existed) `own`
 * decides between own values and `fallback`.
 */
function sanitizeBar(input: unknown, fallback: BarMode): BarSurface {
	const v = (typeof input === 'object' && input !== null ? input : {}) as Record<string, unknown>;
	const mode = BAR_MODES.includes(v.mode as BarMode)
		? (v.mode as BarMode)
		: v.own === true
			? 'own'
			: fallback;
	return { ...sanitizeFloating(input), own: mode === 'own', mode };
}

function sanitizeDialogs(input: unknown): DialogSurface {
	const v = (typeof input === 'object' && input !== null ? input : {}) as Record<string, unknown>;
	return { ...sanitizeFloating(input), dim: inRange(v.dim, LIMITS.dialogDim, 70) };
}

export function defaultEffects(): Effects {
	return {
		enabled: true,
		interaction: 'subtle',
		transitions: true,
		skeleton: true,
		micro: true,
		pulse: false,
		gradient: false,
		illustrations: true,
		shortcuts: true,
	};
}

function sanitizeEffects(input: unknown): Effects {
	const d = defaultEffects();
	if (typeof input !== 'object' || input === null) return d;
	const v = input as Record<string, unknown>;
	const out = { ...d };
	out.interaction = oneOf(v.interaction, ['off', 'subtle', 'expressive'], d.interaction);
	for (const key of ['enabled', ...EFFECT_IDS] as const) {
		if (typeof v[key] === 'boolean') out[key] = v[key] as boolean;
	}
	return out;
}

/** Whether an effect is in use: switched on and the main switch on too. */
export function effectOn(a: Appearance, id: EffectId): boolean {
	return a.fx.enabled && a.fx[id];
}

function oneOf<T extends string>(value: unknown, allowed: readonly T[], fallback: T): T {
	return allowed.includes(value as T) ? (value as T) : fallback;
}

function inRange(value: unknown, limit: { min: number; max: number }, fallback: number): number {
	if (typeof value !== 'number' || !Number.isFinite(value)) return fallback;
	return Math.min(limit.max, Math.max(limit.min, Math.round(value)));
}

function hex(value: unknown, fallback: Hex): Hex {
	return isHex(value) ? value.toUpperCase() : fallback;
}

/**
 * Turns anything (stored settings, also from older versions) into valid
 * settings. Unknown or broken values fall back to the defaults.
 */
export function sanitizeAppearance(input: unknown, legacy?: unknown): Appearance {
	const d = defaultAppearance();
	if (typeof input !== 'object' || input === null) return d;
	// Glow and animation were set in the dashboard editor before 0.30.0
	// (dashboard preferences, "visual"); they count until the appearance
	// has its own.
	const old = (typeof legacy === 'object' && legacy !== null ? legacy : {}) as Record<
		string,
		unknown
	>;
	const v: Record<string, unknown> = {
		glow: old.glow,
		glowColor: old.glowColor,
		motion: old.motion,
		duration: old.duration,
		...(input as Record<string, unknown>),
	};
	const custom = (typeof v.custom === 'object' && v.custom !== null ? v.custom : {}) as Record<
		string,
		unknown
	>;
	return {
		desktopProfile: oneOf(v.desktopProfile, DESKTOP_PROFILES, 'custom'),
		theme: oneOf(v.theme, THEME_IDS, d.theme),
		accent: oneOf(v.accent, [...ACCENT_IDS, 'custom'] as const, d.accent),
		customAccent: hex(v.customAccent, d.customAccent),
		style: oneOf(v.style, SURFACE_STYLES, d.style),
		glass: inRange(v.glass, LIMITS.glass, d.glass),
		blur: inRange(v.blur, LIMITS.blur, d.blur),
		shine: inRange(v.shine, LIMITS.shine, d.shine),
		rTile: inRange(v.rTile, LIMITS.rTile, d.rTile),
		rCtl: inRange(v.rCtl, LIMITS.rCtl, d.rCtl),
		font: inRange(v.font, LIMITS.font, d.font),
		density: oneOf(v.density, DENSITIES, d.density),
		bg: oneOf(v.bg, BACKGROUNDS, d.bg),
		dim: inRange(v.dim, LIMITS.dim, d.dim),
		bgVersion: typeof v.bgVersion === 'number' && v.bgVersion > 0 ? Math.floor(v.bgVersion) : 0,
		custom: {
			bg: hex(custom.bg, d.custom.bg),
			surface: hex(custom.surface, d.custom.surface),
			header: hex(custom.header, d.custom.header),
			text: hex(custom.text, d.custom.text),
			border: hex(custom.border, d.custom.border),
		},
		glow: inRange(v.glow, LIMITS.glow, d.glow),
		glowColor: isHex(v.glowColor) ? v.glowColor.toUpperCase() : '',
		motion: typeof v.motion === 'boolean' ? v.motion : d.motion,
		duration: inRange(v.duration, LIMITS.duration, d.duration),
		fx: sanitizeEffects(v.fx),
		menus: sanitizeFloating(v.menus),
		bars: sanitizeBar(v.bars, 'opaque'),
		sidebar: sanitizeBar(v.sidebar, 'tiles'),
		dialogs: sanitizeDialogs(v.dialogs),
		nav: sanitizeNav(v.nav),
		saturation: inRange(v.saturation, LIMITS.saturation, d.saturation),
	};
}

/**
 * §132 (owner 29.11.2026): Settings › Appearance offers only mode
 * (light/dark/automatic), accent, transparency, font size, density, motion,
 * effects, wallpaper and the dock. What it no longer offers is ignored here
 * and the standard used instead: dark variants and own colours (dark is
 * Graphit), corners, colour strength, shine, glow, own menu and dialog
 * values, the dimming behind dialogs and the desktop profiles. The stored
 * values stay untouched, so that older versions still read them (way back).
 * Every account look is applied through this function.
 */
export function accountLook(a: Appearance): Appearance {
	const d = defaultAppearance();
	return {
		...a,
		desktopProfile: 'custom',
		theme: a.theme === 'hell' || a.theme === 'auto' ? a.theme : 'graphit',
		custom: d.custom,
		// Older versions saved the "Deckend" endpoint with glass and blur still on.
		...(liquidOf(a.glass) === 100 ? { glass: 0, blur: 0, style: 'flat' as const } : {}),
		shine: d.shine,
		rTile: d.rTile,
		rCtl: d.rCtl,
		glow: d.glow,
		glowColor: d.glowColor,
		saturation: d.saturation,
		menus: { ...a.menus, own: false },
		dialogs: { ...a.dialogs, own: false, dim: d.dialogs.dim },
	};
}

/**
 * The settings as the simple appearance page (PLAN 64) means them: its
 * sliders count everywhere. Transparency or blur make the surfaces glass
 * (both at 0: flat), and menus and dialogs follow those values instead of
 * own ones kept from older versions. The stored fields stay for the way back.
 */
export function globalLook(a: Appearance): Appearance {
	return {
		...a,
		style: a.glass === 0 && a.blur === 0 ? 'flat' : 'glass',
		menus: { ...a.menus, own: false },
		dialogs: { ...a.dialogs, own: false },
	};
}

/**
 * Opacity of the desktop's own glass (menus, panels, dock plate, phone
 * search): follows "Transparenz", gentler than the tiles, so text on it stays
 * readable (the 70 % of 0.58 at the default).
 */
export function deskAlpha(a: Appearance, palette: Palette): number {
	if (a.style !== 'glass') return 1;
	return Math.max(1 - a.glass / 150, palette.dark ? 0.45 : 0.55);
}

/**
 * The one glass slider of the appearance page ("Durchsichtig ↔ Deckend",
 * 0–100 in steps of 5) and the stored `glass` value. Whole percent since
 * 1.73, so every step comes back as itself (70 used to show 65).
 */
export function liquidOf(glass: number): number {
	return Math.max(0, Math.min(100, Math.round((80 - glass) / 0.75 / 5) * 5));
}
export function glassOf(liquid: number): number {
	return liquid >= 100 ? 0 : Math.round(80 - 0.75 * liquid);
}

/**
 * Opacity of every surface of the phone shell in a light theme (pages, bars,
 * cards). The dark tone (--nord-chrome) uses --desk-alpha with at least 55 %;
 * dark text on a light glass needs a little more cover over the wallpaper.
 */
export function phoneAlpha(a: Appearance, palette: Palette): number {
	const alpha = deskAlpha(a, palette);
	return palette.dark ? alpha : Math.max(alpha, 0.62);
}

/** The colors of a theme. `systemLight` decides what "auto" means right now. */
export function resolvePalette(a: Appearance, systemLight: boolean): Palette {
	// §132: own colours are gone; a stored "eigen" shows Graphit.
	if (a.theme === 'eigen') return THEMES.graphit;
	if (a.theme === 'auto') return systemLight ? THEMES.hell : THEMES.graphit;
	return THEMES[a.theme];
}

/** The accent as picked, before it is adapted to the theme. */
export function pickedAccent(a: Appearance): Hex {
	return a.accent === 'custom' ? a.customAccent : ACCENTS[a.accent].hex;
}

/**
 * The accent as used: with the colour strength, and darkened on light themes
 * until it is visible (3:1).
 */
export function resolveAccent(a: Appearance, palette: Palette): Hex {
	const factor = (a.saturation ?? 100) / 100;
	if (palette.dark) return saturate(pickedAccent(a), factor);
	const base = a.accent !== 'custom' ? ACCENTS[a.accent].dark : a.customAccent;
	return darkenFor(saturate(base, factor), palette.bg, 3);
}

/** Opacity of glass surfaces. Limited so that text stays readable. */
export function glassAlpha(a: Appearance, palette: Palette): number {
	const alpha = 1 - a.glass / 100;
	// On a plain background there is nothing behind the glass that could
	// disturb the text, so no limit is needed there.
	if (a.bg === 'solid') return alpha;
	return Math.max(alpha, palette.dark ? 0.35 : 0.5);
}

/** The glass values a menu or dialog uses: its own, or those of the tiles. */
export function floatingValues(
	a: Appearance,
	s: FloatingSurface,
): { glass: number; blur: number; shine: number } {
	return s.own
		? { glass: s.glass, blur: s.blur, shine: s.shine }
		: { glass: a.glass, blur: a.blur, shine: a.shine };
}

/**
 * Opacity of a glass menu or dialog. Unlike tiles they always lie over
 * other content, so the limit holds on a plain background as well: own
 * values at least 35 % (dark) or 50 % (light), like tiles; following the
 * tiles at least FLOATING_INHERIT_MIN as before.
 */
export function floatingAlpha(a: Appearance, s: FloatingSurface, palette: Palette): number {
	const { glass } = floatingValues(a, s);
	const alpha = 1 - glass / 100;
	if (!s.own) return Math.max(alpha, FLOATING_INHERIT_MIN);
	return Math.max(alpha, palette.dark ? 0.35 : 0.5);
}

function shineColor(shine: number, dark: boolean): string {
	return `rgba(255, 255, 255, ${(dark ? shine * 0.5 : 0.4 + shine * 0.5).toFixed(2)})`;
}

/** Contrast of normal text on surfaces; below 4.5 the editor warns. */
export function textContrast(palette: Palette): number {
	return contrast(palette.text, palette.surface);
}

const ON_ACCENT_DARK: Hex = '#0B1622';
const ON_ACCENT_LIGHT: Hex = '#FFFFFF';

/**
 * All CSS variables for the given settings. Set them on <html> for the whole
 * UI, or on any element to preview settings inside it.
 */
export function cssVariables(a: Appearance, systemLight: boolean): Record<string, string> {
	const p = resolvePalette(a, systemLight);
	const accent = resolveAccent(a, p);
	const alpha = glassAlpha(a, p);
	const shine = a.shine / 100;
	const menu = floatingValues(a, a.menus);
	const menuAlpha = floatingAlpha(a, a.menus, p);
	const dialog = floatingValues(a, a.dialogs);
	const dialogAlpha = floatingAlpha(a, a.dialogs, p);
	return {
		'--bg': p.bg,
		'--surface': p.surface,
		'--header': p.header,
		'--border': p.border,
		'--text': p.text,
		'--muted': p.muted,
		'--track': p.track,
		'--chip': p.chip,
		'--accent': accent,
		'--on-accent': contrast(accent, ON_ACCENT_DARK) >= 4.5 ? ON_ACCENT_DARK : ON_ACCENT_LIGHT,
		'--surface-alpha': alpha.toFixed(2),
		'--glass-blur': `${a.blur}px`,
		'--glass-shine': shine.toFixed(2),
		'--radius-tile': `${a.rTile}px`,
		'--radius-ctl': `${a.rCtl}px`,
		'--font-scale': (a.font / 100).toFixed(2),
		// PLAN 64: the desktop's own surfaces follow the global sliders too.
		'--radius-scale': (a.rTile / 14).toFixed(2),
		'--desk-alpha': deskAlpha(a, p).toFixed(2),
		'--desk-surface': withAlpha(p.surface, deskAlpha(a, p)),
		// 1.73: the phone's light glass follows the same slider as its dark tone.
		'--phone-surface': withAlpha(p.surface, phoneAlpha(a, p)),
		'--desk-blur': a.style === 'glass' ? `${Math.round(a.blur * 1.2)}px` : '0px',
		'--wallpaper-filter': `saturate(${((a.saturation ?? 100) / 100).toFixed(2)})`,
		// Derived values the surface styles in app.css are built from.
		'--glass-surface': withAlpha(p.surface, alpha),
		'--glass-border': p.dark ? 'rgba(255, 255, 255, 0.12)' : 'rgba(255, 255, 255, 0.7)',
		'--glass-shine-color': shineColor(shine, p.dark),
		// Menus and dialogs (app.css builds --menu-*/--dialog-* surfaces from these).
		'--menu-alpha': menuAlpha.toFixed(2),
		'--menu-blur': `${menu.blur}px`,
		'--menu-shine': (menu.shine / 100).toFixed(2),
		'--glass-menu': withAlpha(p.surface, menuAlpha),
		'--menu-shine-color': shineColor(menu.shine / 100, p.dark),
		'--dialog-alpha': dialogAlpha.toFixed(2),
		'--dialog-blur': `${dialog.blur}px`,
		'--dialog-shine': (dialog.shine / 100).toFixed(2),
		'--glass-dialog': withAlpha(p.surface, dialogAlpha),
		'--dialog-shine-color': shineColor(dialog.shine / 100, p.dark),
		'--glass-shadow': `rgba(0, 0, 0, ${p.dark ? 0.3 : 0.08})`,
		'--outline-border': p.dark ? shade(p.border, 0.12) : shade(p.border, -0.15),
		'--overlay': withAlpha(p.dark ? p.bg : p.text, a.dialogs.dim / 100),
		'--bg-dim': (a.dim / 100).toFixed(2),
		// A shadow list entry even when off, so it can follow --panel-shadow.
		'--panel-glow': a.glow
			? `0 0 24px color-mix(in srgb, ${a.glowColor || accent} ${a.glow}%, transparent)`
			: '0 0 0 transparent',
		'--metric-duration': `${a.motion ? a.duration : 0}ms`,
		'--accent-2': rotateHue(accent, 38),
		'--accent-fill': effectOn(a, 'gradient')
			? `linear-gradient(135deg, ${accent}, ${rotateHue(accent, 38)})`
			: accent,
	};
}

/** The data attributes that go with cssVariables(). */
export function dataAttributes(a: Appearance, systemLight: boolean): Record<string, string> {
	return {
		'data-theme': a.theme,
		'data-mode': resolvePalette(a, systemLight).dark ? 'dark' : 'light',
		'data-surface': a.style,
		'data-density': a.density === 'kompakt' ? 'compact' : 'normal',
		'data-fx-interaction': a.fx.enabled && a.motion ? a.fx.interaction : 'off',
		...Object.fromEntries(
			EFFECT_IDS.map((id) => [`data-fx-${id}`, effectOn(a, id) ? 'on' : 'off']),
		),
	};
}
