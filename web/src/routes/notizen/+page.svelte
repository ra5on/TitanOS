<script lang="ts">
	// 1.56 (PLAN §140): Notizen – a program in its window, on the phone and,
	// started from the home screen (/notizen?app=1), a web app of its own.
	import { page } from '$app/state';
	import { notesAppMode } from '#lib/notes-app.ts';
	import NotesApp from '#lib/notes/NotesApp.svelte';
	import { t } from '#lib/i18n/index.svelte.ts';
	import { pageTitle } from '#lib/page-title.svelte.ts';

	import { onMount } from 'svelte';
	import { appearance, currentLook } from '#lib/theme/appearance.svelte.ts';
	import { cssVariables, dataAttributes } from '#lib/theme/themes.ts';
	import {
		readNotesDisplay,
		saveNotesDisplay,
		notesDisplayKey,
		type NotesDisplay,
	} from '#lib/notes/display.ts';

	let display = $state<NotesDisplay>(readNotesDisplay());

	function changeDisplay(next: NotesDisplay) {
		display = next;
		saveNotesDisplay(next);
	}
	onMount(() => {
		const sync = (event: StorageEvent) => {
			if (event.key === notesDisplayKey || event.key === null) display = readNotesDisplay();
		};
		window.addEventListener('storage', sync);
		return () => window.removeEventListener('storage', sync);
	});

	const look = $derived.by(() => {
		const global = currentLook();
		return {
			...global,
			theme:
				display.mode === 'auto'
					? global.theme
					: display.mode === 'light'
						? ('hell' as const)
						: ('graphit' as const),
			glass: 100 - display.opacity,
			style: display.opacity === 100 ? ('flat' as const) : ('glass' as const),
		};
	});
	const variables = $derived(
		Object.entries(cssVariables(look, appearance.systemLight))
			.map(([key, value]) => key + ':' + value)
			.join(';'),
	);

	const standalone = $derived(notesAppMode(page.url));
	$effect(() => {
		const shown = t('notes.title');
		pageTitle.value = shown;
		return () => {
			if (pageTitle.value === shown) pageTitle.value = '';
		};
	});
</script>

<div
	class="notes-appearance"
	{...dataAttributes(look, appearance.systemLight)}
	style={variables}
	style:--notes-opacity={display.opacity + '%'}
>
	<NotesApp {standalone} {display} {changeDisplay} />
</div>

<style>
	.notes-appearance {
		display: contents;
		color: var(--text);
		--srow-bg: color-mix(in srgb, var(--text) 4.5%, transparent);
		--srow-hover: color-mix(in srgb, var(--text) 7.5%, transparent);
		--srow-line: color-mix(in srgb, var(--text) 9%, transparent);
		--notes-canvas: color-mix(in srgb, var(--bg) var(--notes-opacity), transparent);
	}
	.notes-appearance :global(.cf.notes) {
		background: var(--notes-canvas);
		color: var(--text);
	}
	.notes-appearance :global(.cf.levels.notes) {
		flex: 1 0 auto;
	}
	.notes-appearance :global(.cf.notes.wide > .cf-side),
	.notes-appearance :global(.cf.notes.wide > .cf-list),
	.notes-appearance :global(.cf.notes.wide > .cf-aside) {
		background: var(--srow-bg);
	}
	@media (prefers-reduced-transparency: reduce) {
		.notes-appearance {
			--notes-canvas: var(--bg);
		}
	}
</style>
