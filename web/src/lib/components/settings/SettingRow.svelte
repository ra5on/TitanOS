<script lang="ts" module>
	// Which rows a browser left open or closed, per page and row (like the
	// groups of style E3 before): { "/settings/energy#schedule": true }.
	const KEY = 'titanos.settings.rows';
	function stored(): Record<string, boolean> {
		try {
			return JSON.parse(localStorage.getItem(KEY) ?? '{}') as Record<string, boolean>;
		} catch {
			return {};
		}
	}
	function remember(key: string, open: boolean) {
		try {
			const all = stored();
			delete all[key];
			all[key] = open;
			const keys = Object.keys(all);
			for (const old of keys.slice(0, Math.max(0, keys.length - 300))) delete all[old];
			localStorage.setItem(KEY, JSON.stringify(all));
		} catch {
			/* private window: only for this visit */
		}
	}
</script>

<script lang="ts">
	// PLAN 78-1 (owner 10.11.2026, draft 78): one setting is one flat row –
	// symbol, name, a short explanation, on the right its value, switch,
	// choice or button. A setting with parts opens downward inside its row
	// (chevron on the right); closed, it says its state as a summary on the
	// right. Open or closed is remembered per row in this browser. With `href`
	// the row is a link to another page. Styles: app.css (.srow).
	import type { Snippet } from 'svelte';
	import { untrack } from 'svelte';
	import { page } from '$app/state';
	import Icon, { type IconName } from '#lib/components/Icon.svelte';
	import { t } from '#lib/i18n/index.svelte.ts';

	type Props = {
		title: string;
		/** A short explanation below the name. */
		desc?: string;
		icon?: IconName;
		/** Names the row for its remembered state and as an anchor (#id). */
		id?: string;
		/** The id of the control this row names (makes the name its label). */
		for?: string;
		/** The state in a few words, at the right (e.g. "An · 2 Zeiten"). */
		summary?: string;
		/** The row leads to another page. */
		href?: string;
		/** Open at first; the browser's remembered state wins. */
		open?: boolean;
		/** Other anchors on this page that open the row (parts inside it). */
		anchors?: string[];
		/** After the name: a badge ("neu"), a help tip. */
		badge?: Snippet;
		/** Instead of `desc` when it needs markup. */
		description?: Snippet;
		/** Value, switch, choice or button at the right. */
		control?: Snippet;
		/** The parts: SettingSub rows and .srow-block content. */
		children?: Snippet;
		/**
		 * 1.47: a button beside a link row ("Nach Updates suchen"); the row
		 * still leads to its page, the button stands outside the link.
		 */
		action?: Snippet;
	};
	let {
		title,
		desc,
		icon,
		id,
		for: labelFor,
		summary,
		href,
		open = $bindable(false),
		anchors = [],
		badge,
		description,
		control,
		children,
		action,
	}: Props = $props();

	const uid = $props.id();
	const bodyId = $derived(`${id ?? uid}-parts`);
	const key = $derived(id ? `${page.url.pathname.replace(/\/$/, '')}#${id}` : '');
	// The remembered state, once the page runs in the browser.
	$effect(() => {
		if (!key || !children) return;
		const was = stored()[key];
		if (typeof was === 'boolean') untrack(() => (open = was));
	});
	// A link to this row (search, a notification) opens it and brings it into view.
	let el = $state<HTMLElement>();
	$effect(() => {
		const hash = page.url.hash.slice(1);
		if (!hash || !children || !(hash === id || anchors.includes(hash))) return;
		untrack(() => (open = true));
		requestAnimationFrame(() =>
			(document.getElementById(hash) ?? el)?.scrollIntoView({ block: 'start' }),
		);
	});
	// PLAN 86: the settings search opens the row it leads to (settings-jump.ts);
	// that is no choice of the user, so it is not remembered.
	$effect(() => {
		const row = el;
		if (!row || !children) return;
		const opener = () => (open = true);
		row.addEventListener('titanos-open', opener);
		return () => row.removeEventListener('titanos-open', opener);
	});
	function toggle() {
		open = !open;
		if (key) remember(key, open);
	}
	// A click on the row opens it too; its own controls keep their click.
	function headClick(event: MouseEvent) {
		if (!children) return;
		if ((event.target as Element).closest('a, button, input, select, textarea, label')) return;
		toggle();
	}
	// 1.42 (§127): the symbol of a row lies on a coloured tile like in the
	// settings of iOS; the colour follows the kind of setting.
	const TILE: Record<string, string> = {
		bell: '#ff3b30',
		shield: '#8e8e93',
		lock: '#30b0c7',
		unlock: '#30b0c7',
		key: '#ff9f0a',
		users: '#ff9f0a',
		person: '#0a84ff',
		globe: '#5e5ce6',
		tailnet: '#5e5ce6',
		clock: '#5e5ce6',
		disk: '#ff9f0a',
		archive: '#34c759',
		folder: '#0a84ff',
		search: '#5e5ce6',
		zap: '#ffcc00',
		power: '#8e8e93',
		battery: '#34c759',
		chip: '#8e8e93',
		gpu: '#8e8e93',
		memory: '#0a84ff',
		palette: '#ff2d55',
		box: '#30b0c7',
		download: '#0a84ff',
		refresh: '#0a84ff',
		info: '#8e8e93',
		mail: '#0a84ff',
		calendar: '#ff3b30',
		phone: '#34c759',
		device: '#34c759',
		camera: '#ff9f0a',
		mic: '#ff9f0a',
		sparkle: '#bf5af2',
		home: '#30b0c7',
		monitor: '#0a84ff',
		terminal: '#3a3a3c',
		external: '#bf5af2',
		check: '#34c759',
		activity: '#34c759',
		tool: '#8e8e93',
		gear: '#8e8e93',
	};
	const tile = $derived(icon ? (TILE[icon] ?? '#0a84ff') : '');
</script>

{#snippet text()}
	<div class="srow-text">
		{#if labelFor}<label class="srow-title" for={labelFor}
				>{title}{#if badge}{@render badge()}{/if}</label
			>{:else if children}<h3 class="srow-title">
				{title}{#if badge}{@render badge()}{/if}
			</h3>{:else}<span class="srow-title"
				>{title}{#if badge}{@render badge()}{/if}</span
			>{/if}
		{#if description}<div class="srow-desc">{@render description()}</div>{:else if desc}<p
				class="srow-desc"
			>
				{desc}
			</p>{/if}
	</div>
{/snippet}

{#if href && action}
	<div class="srow split" class:plain={!icon} {id}>
		<div class="srow-head">
			<a class="srow-link" {href}>
				{#if icon}<span class="srow-ico" style:--ios-tile={tile} aria-hidden="true"
						><Icon name={icon} size={19} fill /></span
					>{/if}
				{@render text()}
				{#if summary || control}<span class="srow-ctl"
						>{#if summary}<span class="srow-summary">{summary}</span
							>{/if}{#if control}{@render control()}{/if}</span
					>{/if}
			</a>
			<span class="srow-ctl srow-action">{@render action()}</span>
		</div>
	</div>
{:else if href}
	<a class="srow" class:plain={!icon} {href} {id}>
		<div class="srow-head">
			{#if icon}<span class="srow-ico" style:--ios-tile={tile} aria-hidden="true"
					><Icon name={icon} size={19} fill /></span
				>{/if}
			{@render text()}
			{#if summary || control}<span class="srow-ctl"
					>{#if summary}<span class="srow-summary">{summary}</span
						>{/if}{#if control}{@render control()}{/if}</span
				>{/if}
			<span class="srow-chev" aria-hidden="true"><Icon name="chevronRight" size={16} /></span>
		</div>
	</a>
{:else}
	<div class="srow" class:open={!!children && open} class:plain={!icon} {id} bind:this={el}>
		<!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
		<div class="srow-head" class:can-open={!!children} onclick={headClick}>
			{#if icon}<span class="srow-ico" style:--ios-tile={tile} aria-hidden="true"
					><Icon name={icon} size={19} fill /></span
				>{/if}
			{@render text()}
			{#if summary || control}<div class="srow-ctl">
					{#if summary}<span class="srow-summary">{summary}</span
						>{/if}{#if control}{@render control()}{/if}
				</div>{/if}
			{#if children}<button
					type="button"
					class="srow-chev"
					aria-expanded={open}
					aria-controls={bodyId}
					aria-label="{title}: {t(open ? 'settings.groupClose' : 'settings.groupOpen')}"
					onclick={toggle}><Icon name="chevronDown" size={16} /></button
				>{/if}
		</div>
		{#if children && open}<div class="srow-body" id={bodyId}>{@render children()}</div>{/if}
	</div>
{/if}
