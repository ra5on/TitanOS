<script lang="ts">
	// The places of the file manager: on the page a tile beside the list, in a
	// window of the desktop the window's one side bar (PLAN 69).
	import type { FileRoot } from '#lib/api.ts';
	import Icon from '#lib/components/Icon.svelte';
	import { inWindow } from '#lib/desktop/frame.ts';
	import { t } from '#lib/i18n/index.svelte.ts';
	import type { FilesPage } from './files-page.svelte.ts';
	import Places from './Places.svelte';
	import { hasTrash } from './commands.ts';
	import { sectionShown } from '#lib/file-side.ts';
	import { sideOrder } from '#lib/side-order.svelte.ts';

	let { p, roots }: { p: FilesPage; roots: FileRoot[] } = $props();
	// 1.43: "Zuletzt" lists the folders opened before on this page, newest
	// first, like "Gehe zu › Zuletzt" of the menu bar (files-menu.ts).
	const recent = $derived.by(() => {
		const seen = new Set<string>();
		const out: { root: string; path: string; label: string }[] = [];
		for (const step of [...p.steps.back].reverse()) {
			const key = step.root + '\n' + step.path;
			if (seen.has(key) || (step.root === p.rootId && step.path === p.dir)) continue;
			seen.add(key);
			const name = roots.find((r) => r.id === step.root)?.name ?? step.root;
			out.push({
				root: step.root,
				path: step.path,
				label: [name, ...step.path.split('/').filter(Boolean)].join(' › '),
			});
		}
		return out.slice(0, 8);
	});
	const trashHere = $derived(hasTrash(p.root));
	// 1.51 (PLAN 141): order and switches from Einstellungen › Dateien.
	const side = $derived(sideOrder());
</script>

<nav
	id="file-places"
	class="places"
	class:tile={!inWindow}
	class:windowed={inWindow}
	class:folded={inWindow && p.sideFolded}
	class:open={p.placesOpen}
	aria-label={t('files.places')}
>
	{#if !p.phone}<div class="side-title" aria-hidden="true">{t('files.title')}</div>{/if}
	<div class="side-tree">
		<Places
			{recent}
			sectionOrder={side.files}
			hidden={side.filesHidden}
			windowed={inWindow}
			{roots}
			current={p.trash ? '' : p.rootId}
			dir={p.dir}
			showHidden={p.prefs.showHidden}
			admin={p.canAdminister}
			usbDevices={p.usb.devices}
			usbBusy={p.usb.busy}
			usbLoadError={p.usb.loadError}
			backups={p.usb.backups}
			backupLoadError={p.usb.backupLoadError}
			backupProgressError={p.usb.progressError}
			openingBackup={p.usb.opening}
			favorites={p.visibleFavorites}
			onopen={p.open}
			onusb={(device, action) => p.usb.action(device, action)}
			onbackup={(backup, restore) => p.usb.openBackup(backup, restore)}
			onrefreshbackups={() => {
				p.usb.loadBackups();
				p.usb.load();
			}}
			onmanagefavorites={() => (p.favoriteManager = true)}
			onremovefavorite={(favorite) =>
				p.prefs.saveFavorites(p.prefs.favorites.filter((f) => f !== favorite))}
		/>
	</div>
	<!-- 1.43 (draft files-desktop): the recycle bin of the open place at the
	     bottom; USB drives and the stick have none, the entry says so. -->
	{#if sectionShown('trash', side.filesHidden)}<div class="side-bin">
			<button
				type="button"
				class="side-item bin"
				class:current={p.trash}
				aria-current={p.trash ? 'location' : undefined}
				disabled={!trashHere}
				title={p.sideFolded && inWindow ? t('files.trash') : undefined}
				aria-label={p.sideFolded && inWindow ? t('files.trash') : undefined}
				onclick={() => p.command('trash')}
				><span class="bin-tile" aria-hidden="true"><Icon name="trash" size={17} fill /></span><span
					class="bin-text"
					>{t('files.trash')}{#if !trashHere}<small>{t('files.side.trashNone')}</small>{/if}</span
				></button
			>
		</div>{/if}
	{#if inWindow}
		<!-- PLAN 69: the program's other entries and folding, as in every window's side bar. -->
		<div class="side-foot">
			<span class="side-group">{t('desktop.side.settings')}</span>
			<a
				class="side-item"
				href="/settings/files"
				title={p.sideFolded ? t('desktop.side.filesSettings') : undefined}
				aria-label={p.sideFolded ? t('desktop.side.filesSettings') : undefined}
				><Icon name="gear" size={17} /><span>{t('desktop.side.filesSettings')}</span></a
			>
			<button
				type="button"
				class="side-item side-fold"
				onclick={p.foldSide}
				title={p.sideFolded ? t('desktop.window.unfold') : undefined}
				aria-label={p.sideFolded ? t('desktop.window.unfold') : undefined}
				><Icon name="sidebar" size={17} /><span>{t('desktop.window.fold')}</span></button
			>
		</div>
	{/if}
</nav>

<style>
	.places {
		display: flex;
		flex-direction: column;
		gap: 2px;
		padding: var(--space-2);
		position: sticky;
		top: calc(var(--header-height, 0px) + var(--gap));
		max-height: calc(100vh - var(--header-height, 0px) - 2 * var(--gap) - 40px);
		overflow: auto;
	}

	/* PLAN 69: in a window of the desktop the places are the window's one side
	   bar (the window draws none on this page): same width, surface, group
	   headings and highlighted entry as the side bar of every other window. */
	.side-foot {
		display: none;
	}
	.side-group {
		margin: var(--space-3) var(--space-2-5) var(--space-1);
		font-size: var(--text-xs);
		color: var(--muted);
		text-transform: uppercase;
		letter-spacing: 0.05em;
	}
	.side-item {
		display: flex;
		align-items: center;
		gap: var(--space-2-5);
		min-height: 36px;
		padding: var(--space-1-5) var(--space-2-5);
		border: 0;
		border-radius: calc(9px * var(--radius-scale, 1));
		background: none;
		color: var(--text);
		font: inherit;
		text-align: left;
		text-decoration: none;
		cursor: pointer;
		width: 100%;
	}
	.side-item :global(svg) {
		flex: none;
		color: var(--muted);
	}
	.side-item:hover {
		background: color-mix(in srgb, var(--text) 7%, transparent);
	}
	.side-item:focus-visible {
		outline: 2px solid var(--accent);
		outline-offset: -2px;
	}
	.side-fold {
		color: var(--muted);
		margin-top: var(--space-1-5);
	}
	/* 1.43: large title like the side bar of the Files app on iOS. */
	.side-title {
		padding: var(--space-2) var(--space-2-5) var(--space-3);
		font-size: 1.75rem;
		font-weight: 700;
		line-height: 1.15;
		overflow-wrap: break-word;
	}
	.side-bin {
		flex: none;
		padding-top: var(--space-2);
	}
	.side-item.bin {
		min-height: 42px;
	}
	.side-item.bin:disabled {
		cursor: default;
	}
	.side-item.bin:disabled:hover {
		background: none;
	}
	.side-item.bin.current {
		background: color-mix(in srgb, var(--text) 12%, transparent);
		font-weight: 600;
	}
	.bin-tile {
		display: inline-grid;
		place-items: center;
		flex: none;
		width: 28px;
		height: 28px;
		border-radius: 8px;
		color: #fff;
		background-color: #737a86;
		background-image: linear-gradient(180deg, rgb(255 255 255 / 0.28), rgb(0 0 0 / 0.12));
		box-shadow: inset 0 1px 0 rgb(255 255 255 / 0.3);
	}
	.side-item .bin-tile :global(svg) {
		color: #fff;
	}
	.bin-text {
		display: flex;
		flex-direction: column;
		min-width: 0;
		overflow-wrap: break-word;
	}
	.bin-text small {
		color: var(--muted);
		font-size: var(--text-sm);
	}
	@media (min-width: 761px) {
		.places.windowed {
			position: sticky;
			z-index: 25;
			top: 0;
			/* 1.47 (owner 29.11.2026): it ends above the window's status bar –
			   "Seitenleiste einklappen" lay on "8 Einträge". */
			height: calc(100dvh - var(--statusbar-height, 0px));
			width: auto;
			max-height: none;
			gap: 0;
			padding: var(--space-3) var(--space-2-5);
			overflow: hidden;
			/* The same opaque pane as the window's side bar (PLAN 71). */
			background:
				linear-gradient(
					180deg,
					color-mix(in srgb, var(--text) 3%, transparent),
					color-mix(in srgb, var(--accent) 3%, transparent)
				),
				color-mix(in srgb, var(--surface) 88%, var(--bg));
			border-right: 1px solid var(--border);
		}
		.places.windowed.folded {
			padding: var(--space-3) var(--space-2);
			align-items: center;
		}
		.side-tree {
			flex: 1;
			min-height: 0;
			overflow-x: hidden;
			overflow-y: auto;
			/* The scroll bar gets a lane of its own instead of lying over the names
			   (owner 9.11.2026); overlay scroll bars keep a small distance too. */
			scrollbar-gutter: stable;
			scrollbar-width: thin;
			padding-right: var(--space-1);
		}
		.folded .side-tree,
		.folded .side-group,
		.folded .side-title,
		.folded .side-item > span:not(.bin-tile) {
			display: none;
		}
		.folded .side-bin {
			display: flex;
			justify-content: center;
		}
		.side-foot {
			display: flex;
			flex-direction: column;
			gap: 2px;
			flex: none;
			width: 100%;
		}
		.folded .side-item {
			justify-content: center;
			padding: 0;
			width: 44px;
		}
		.folded .side-foot {
			align-items: center;
		}
		/* The places look like the entries of a window's side bar. */
		.places.windowed :global(.group) {
			margin: var(--space-3) var(--space-2-5) var(--space-1);
			padding: 0;
			font-size: var(--text-xs);
			text-transform: uppercase;
			letter-spacing: 0.05em;
		}
		.places.windowed :global(:is(.name, .place)) {
			min-height: 36px;
			border-radius: calc(12px * var(--radius-scale, 1));
			color: var(--text);
		}
		.places.windowed :global(:is(.name, .place):hover) {
			background: color-mix(in srgb, var(--text) 7%, transparent) !important;
		}
		/* 1.43: the open place has a light rounded fill (draft files-desktop);
		   the text keeps the text colour, so the contrast stays that of the page. */
		.places.windowed :global(:is(.name, .place).current) {
			background: color-mix(in srgb, var(--text) 12%, transparent) !important;
			color: var(--text);
			font-weight: 600;
		}
	}
	@media (max-width: 760px) {
		/* A narrow window: the places unfold under the location like on the phone. */
		.places.windowed {
			background: var(--panel-bg);
			border: 1px solid var(--panel-border);
			border-radius: var(--radius-tile);
		}
		.places.windowed.open {
			flex-direction: column;
		}
		.places.windowed .side-foot {
			display: flex;
			flex-direction: column;
			gap: 2px;
		}
		.places.windowed .side-fold {
			display: none;
		}
	}
	@media (max-width: 760px) {
		.places {
			display: none;
			position: static;
			max-height: none;
		}
		.places.open {
			display: flex;
		}
	}
</style>
