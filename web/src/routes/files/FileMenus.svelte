<script lang="ts">
	import { kyceVisible } from '#lib/kyce/visible.ts';
	import { activeNode } from '#lib/cluster-node.ts';
	import type { FileEntry, FileRoot } from '#lib/api.ts';
	import ContextMenu from '#lib/components/ContextMenu.svelte';
	import Icon, { type IconName } from '#lib/components/Icon.svelte';
	import { previewKind, type FileView } from '#lib/file-actions.ts';
	import { t } from '#lib/i18n/index.svelte.ts';
	import { session } from '#lib/session.svelte.ts';
	import { inTrash, views, type FileCommand } from './commands.ts';
	import { formatBytes, formatDateTime } from '#lib/format.ts';
	import FileIcon from './FileIcon.svelte';
	import { isEditableText } from '#lib/text-files.ts';
	import { appsFor, EDITOR, extOf, webAppKey } from '#lib/webapps/protocol.ts';
	import { appForFile, webapps } from '#lib/webapps/webapps.svelte.ts';
	import { dockerAppForExt, fileOpeners, type FileOpener } from '#lib/docker-opens.ts';
	import { NEW_VM, newVmKind } from '#lib/iso-browser.ts';

	// 1.43 (owner 28.11.2026, draft files-desktop / files-phone-menu): the menu
	// in groups like iOS – open · copy and move · keep and share · information
	// · delete (red, last) – each entry with its symbol and, where one works,
	// its shortcut. On the phone the same menu is an action sheet: the entry on
	// top, the groups as blocks, the symbol on the right.
	import FolderLayoutOptions from './FolderLayoutOptions.svelte';
	import { currentPlace, type MobileViews } from './mobile-views.svelte.ts';

	type Props = {
		mobileViews?: MobileViews;
		/** The menu of entries, opened on one of them. */
		menu: { entry: FileEntry; x: number; y: number } | null;
		/** The menu of the empty part of the folder. */
		background: { x: number; y: number } | null;
		root: FileRoot | undefined;
		selected: string[];
		editable: boolean;
		writable: boolean;
		canPaste: boolean;
		view: FileView;
		/** The text editor may save in this folder. */
		writableText?: boolean;
		/** The folder of the entries, relative to the root (for the Docker apps, PLAN 72). */
		dir?: string;
		/** PLAN 66: opens the entry in an app ("webapp:<id>" or the text editor); always = make it the standard. */
		onopenwith?: (entry: FileEntry, app: string, always: boolean) => void;
		/** Runs a command; the entry is the one the menu was opened on. */
		oncommand: (command: FileCommand, entry?: FileEntry) => void;
		/** PLAN 87, phone: hand a copy of the file to another app (same as swiping the row). */
		onshare?: (entry: FileEntry) => void;
		/** 1.43, phone: the menu is an action sheet (header with the entry, grouped blocks). */
		phone?: boolean;
		/** Whether a folder of this place is a favorite (by its path). */
		favoriteAt?: (path: string) => boolean;
		favoritesFull?: boolean;
		onclose: () => void;
	};
	let {
		mobileViews,
		menu,
		background,
		root,
		selected,
		editable,
		writable,
		canPaste,
		view,
		writableText = false,
		dir = '',
		onopenwith,
		oncommand,
		onshare,
		phone = false,
		favoriteAt = () => false,
		favoritesFull = false,
		onclose,
	}: Props = $props();

	// PLAN 66, draft 03: "Öffnen mit ›" lists the web apps for the type and the
	// text editor; "Immer mit … öffnen" makes the chosen one the standard app.
	let withOpen = $state(false);
	let always = $state(false);
	let pointed = $state('');
	$effect(() => {
		void menu;
		withOpen = false;
		always = false;
		pointed = '';
	});
	// PLAN 72: the Docker apps that open the file come from titand (which
	// knows the app's folders); they follow the web apps under a heading.
	let dockerApps = $state<FileOpener[]>([]);
	$effect(() => {
		const entry = menu?.entry;
		const rootId = root?.id;
		dockerApps = [];
		if (!entry || entry.dir || selected.length !== 1 || !rootId || root?.kind === 'stick') return;
		const path = dir ? `${dir}/${entry.name}` : entry.name;
		let current = true;
		void fileOpeners(rootId, path).then((list) => {
			if (current) dockerApps = list;
		});
		return () => {
			current = false;
		};
	});
	type Choice = { key: string; name: string; note: string; hint?: string; docker?: boolean };
	const choices = $derived.by((): Choice[] => {
		const entry = menu?.entry;
		if (!entry || entry.dir || selected.length !== 1) return [];
		const ext = extOf(entry.name);
		const standard = appForFile(entry.name);
		const list: Choice[] = appsFor(ext, webapps.apps).map((a) => ({
			key: webAppKey(a.id),
			name: a.name,
			note: webAppKey(a.id) === standard ? t('files.openWith.standard') : '',
		}));
		if (writableText && isEditableText(entry.name, entry.size))
			list.push({
				key: EDITOR,
				name: t('files.openWith.editor'),
				note: standard === EDITOR ? t('files.openWith.standard') : t('files.openWith.titanos'),
			});
		// 1.44 (§127): a disk image or an ISO on a volume starts a new VM
		// with it ("Fertiges Abbild" or "Von ISO installieren").
		if (
			root?.kind === 'volume' &&
			['owner', 'admin'].includes(session.data?.user?.role ?? '') &&
			newVmKind(entry.name)
		)
			list.push({ key: NEW_VM, name: t('vmnew.openWith'), note: t('files.openWith.titanos') });
		const dockerStandard = dockerAppForExt(ext);
		for (const o of dockerApps)
			list.push({
				key: 'docker:' + o.app,
				name: o.name,
				docker: true,
				note: o.app === dockerStandard ? t('files.openWith.standard') : '',
				hint: o.mounted
					? undefined
					: o.share
						? t('files.openWith.notMounted', { share: o.share })
						: t('files.openWith.outside'),
			});
		return list;
	});
	const standardApp = $derived.by(() => {
		const entry = menu?.entry;
		if (!entry || entry.dir || selected.length !== 1) return null;
		const docker = dockerAppForExt(extOf(entry.name));
		if (docker && dockerApps.some((o) => o.app === docker)) return 'docker:' + docker;
		const s = appForFile(entry.name);
		return s?.startsWith('webapp:') ? s : null;
	});
	const pathOf = (name: string) => (dir ? `${dir}/${name}` : name);
	// "In den Papierkorb" only where deleting goes there; otherwise the delete is for good.
	const deleteLabel = $derived.by(() => {
		if (!menu || !root) return t('files.delete');
		const names = selected.includes(menu.entry.name) ? selected : [menu.entry.name];
		const binned = names.filter((name) => inTrash(root, pathOf(name))).length;
		return binned === names.length
			? t('files.menu.trash')
			: binned === 0
				? t('files.menu.deleteForever')
				: t('files.delete');
	});
	const pointedName = $derived(
		choices.find((c) => c.key === pointed)?.name ??
			choices.find((c) => c.note === t('files.openWith.standard'))?.name ??
			choices[0]?.name ??
			'',
	);
</script>

{#snippet item(
	icon: IconName | '',
	label: string,
	run: () => void,
	keys = '',
	danger = false,
	disabled = false,
)}
	<button type="button" role="menuitem" class:danger {disabled} onclick={run}
		>{#if icon}<Icon name={icon} size={17} />{:else}<i class="no-icon" aria-hidden="true"
			></i>{/if}<span>{label}</span>{#if keys && !phone}<kbd aria-hidden="true">{keys}</kbd
			>{/if}</button
	>
{/snippet}

{#if menu && root}
	{@const entry = menu.entry}
	{@const one = selected.length === 1}
	{@const stick = root.kind === 'stick'}
	<ContextMenu
		label={one
			? t('files.actionsFor', { name: entry.name })
			: t('files.selected', { count: selected.length })}
		x={menu.x}
		y={menu.y}
		{onclose}
	>
		<div class="fmenu" class:sheet={phone}>
			{#if phone && one}
				<div class="sheet-head" role="presentation">
					<FileIcon name={entry.name} dir={entry.dir} size={34} />
					<span class="head-text"
						><strong>{entry.name}</strong><small
							>{t(entry.dir ? 'files.menu.kindFolder' : 'files.menu.kindFile')}{#if !entry.dir}
								{' · '}{formatBytes(entry.size)}{/if}{#if entry.modified}
								{' · '}{formatDateTime(new Date(entry.modified))}{/if}</small
						></span
					>
				</div>
			{:else if !one}<div class="menu-title" role="presentation">
					{t('files.selected', { count: selected.length })}
				</div>{/if}
			<!-- Open -->
			<div class="mgroup" role="group">
				{#if one && entry.dir}
					{#if !phone}{@render item(
							'arrowRight',
							t('files.menu.open'),
							() => oncommand('openFolder', entry),
							t('shortcuts.enter'),
						)}{/if}
					{#if !phone}{@render item('newWindow', t('files.menu.newWindow'), () =>
							oncommand('newWindow', entry),
						)}{/if}
				{:else if one && standardApp && onopenwith}
					{@render item('arrowRight', t('files.openWith.open'), () =>
						onopenwith(entry, standardApp, false),
					)}
				{/if}
				{#if choices.length && onopenwith}
					<button
						type="button"
						role="menuitem"
						aria-haspopup="true"
						aria-expanded={withOpen}
						onclick={(e) => {
							e.stopPropagation();
							withOpen = !withOpen;
						}}
						><Icon name="external" size={17} /><span>{t('files.openWith.title')}</span><span
							class="chev"
							class:open={withOpen}
							aria-hidden="true"><Icon name="chevronRight" size={14} /></span
						></button
					>
					{#if withOpen}
						<div class="with" role="group" aria-label={t('files.openWith.title')}>
							{#each choices as c, i (c.key)}
								{#if c.docker && !choices[i - 1]?.docker}<div class="group" role="presentation">
										{t('files.openWith.docker')}
									</div>{/if}
								<button
									type="button"
									role="menuitem"
									class="choice"
									onpointerenter={() => (pointed = c.key)}
									onfocus={() => (pointed = c.key)}
									onclick={() => onopenwith(entry, c.key, always)}
									><span>{c.name}</span>{#if c.note}<small class="note">{c.note}</small
										>{/if}{#if c.hint}<small class="hint">{c.hint}</small>{/if}</button
								>
							{/each}
							<label class="always"
								><input type="checkbox" bind:checked={always} /><span
									>{t('files.openWith.always', { app: pointedName })}</span
								></label
							>
						</div>
					{/if}
				{/if}
				{#if one && !entry.dir && previewKind(entry.name, entry.size)}
					{@render item(
						'eye',
						t('files.preview'),
						() => oncommand('preview', entry),
						t('shortcuts.space'),
					)}
				{/if}
				{#if editable}{@render item('edit', t('files.edit'), () => oncommand('edit', entry))}{/if}
				{#if one && !entry.dir && /\.zip$/i.test(entry.name)}
					{@render item('archive', t('files.archiveTitle'), () => oncommand('archive', entry))}
				{/if}
			</div>
			<!-- Copy and move -->
			<div class="mgroup" role="group">
				{#if !stick}
					{@render item(
						'copy',
						t('files.menu.copy'),
						() => oncommand('clipboardCopy', entry),
						`${t('shortcuts.ctrl')}+C`,
					)}
					{#if writable}{@render item(
							'cut',
							t('files.cut'),
							() => oncommand('cut', entry),
							`${t('shortcuts.ctrl')}+X`,
						)}{/if}
					{@render item('copy', t('files.copy'), () => oncommand('copy', entry))}
					{#if writable}{@render item('forward', t('files.move'), () => oncommand('move', entry))}
						{@render item('duplicate', t('files.menu.duplicate'), () =>
							oncommand('duplicate', entry),
						)}{/if}
				{/if}
				{#if writable}
					{#if one}{@render item('edit', t('files.rename'), () => oncommand('rename', entry), 'F2')}
					{:else}{@render item('edit', t('files.renameBatch'), () =>
							oncommand('renameBatch', entry),
						)}{/if}
				{/if}
			</div>
			<!-- Keep and share -->
			<div class="mgroup" role="group">
				{#if one && entry.dir && !stick}
					{@const fav = favoriteAt(pathOf(entry.name))}
					{@render item(
						'star',
						t(fav ? 'files.menu.removeFavorite' : 'files.menu.addFavorite'),
						() => oncommand('favoriteEntry', entry),
						'',
						false,
						!fav && favoritesFull,
					)}
				{/if}
				{#if one}{@render item('link', t('files.menu.shareLink'), () =>
						oncommand('shareLink', entry),
					)}{/if}
				{#if onshare && one && !entry.dir}
					<button
						type="button"
						role="menuitem"
						data-menu-share
						onclick={() => {
							onclose();
							onshare(entry);
						}}><Icon name="external" size={17} /><span>{t('phone.files.share')}</span></button
					>
				{/if}
				{#if one && !entry.dir}{@render item('fileZip', t('files.menu.zip'), () =>
						oncommand('zip', entry),
					)}{/if}
				{@render item('download', t('files.download'), () => oncommand('download', entry))}
				{#if kyceVisible && session.services.kyce && !stick && !activeNode()}
					{@render item('sparkle', t('files.withAgent'), () => oncommand('agent', entry))}
				{/if}
			</div>
			<!-- Information -->
			{#if one}<div class="mgroup" role="group">
					{@render item(
						'info',
						t('files.menu.info'),
						() => oncommand('properties', entry),
						`${t('shortcuts.alt')}+${t('shortcuts.enter')}`,
					)}
				</div>{/if}
			<!-- Delete, red and last -->
			{#if writable}<div class="mgroup" role="group">
					{@render item(
						'trash',
						deleteLabel,
						() => oncommand('delete', entry),
						t('shortcuts.delete'),
						true,
					)}
				</div>{/if}
		</div>
	</ContextMenu>
{/if}

{#if background && root}
	<ContextMenu label={t('files.folderActions')} x={background.x} y={background.y} {onclose}>
		<div class="fmenu" class:sheet={phone}>
			{#if writable}
				<div class="mgroup" role="group">
					{@render item('folder', t('files.newFolder'), () => oncommand('mkdir'))}
					{@render item('fileText', t('files.newFile'), () => oncommand('newFile'))}
				</div>
				<div class="mgroup" role="group">
					{@render item('upload', t('files.upload'), () => oncommand('upload'))}
					{@render item('globe', t('files.urlDownload'), () => oncommand('urlDownload'))}
					{@render item(
						'paste',
						t('files.paste'),
						() => oncommand('paste'),
						`${t('shortcuts.ctrl')}+V`,
						false,
						!canPaste,
					)}
				</div>
			{/if}
			<div class="mgroup" role="group">
				{#if mobileViews}<FolderLayoutOptions
						views={mobileViews}
						place={currentPlace(root.id, dir)}
						close={onclose}
					/>{:else}{#each views as option (option.mode)}
						<button
							type="button"
							role="menuitemradio"
							aria-checked={view === option.mode}
							onclick={() => oncommand(option.mode)}
							><Icon name={option.icon} size={17} /><span>{t(option.label)}</span></button
						>
					{/each}{/if}
			</div>
		</div>
	</ContextMenu>
{/if}

<style>
	.fmenu {
		display: flex;
		flex-direction: column;
		min-width: 15rem;
	}
	.mgroup {
		display: flex;
		flex-direction: column;
	}
	/* A group without an entry for this selection takes no room. */
	.mgroup:not(:has([role^='menuitem'], label)) {
		display: none;
	}
	/* Desktop: the groups are parted by a line, like the menus of iOS and macOS. */
	.fmenu:not(.sheet) .mgroup:has([role^='menuitem']) ~ .mgroup:has([role^='menuitem']) {
		margin-top: var(--space-1);
		padding-top: var(--space-1);
		border-top: 1px solid var(--ios-sep, var(--border));
	}
	.fmenu :global([role^='menuitem']) {
		border-radius: calc(9px * var(--radius-scale, 1));
	}
	.fmenu :global([role^='menuitem'] > svg) {
		flex: none;
		color: var(--muted);
	}
	.fmenu :global([role^='menuitem'].danger > svg) {
		color: var(--error-text);
	}
	.fmenu :global([role^='menuitem'] > span:first-of-type) {
		white-space: normal;
		overflow-wrap: break-word;
	}
	/* Phone: an action sheet – the entry on top, each group a rounded block
	   with inset lines, the symbol on the right of its words. */
	.sheet {
		gap: var(--space-2-5);
		min-width: 0;
	}
	.sheet-head {
		display: flex;
		align-items: center;
		gap: var(--space-3);
		padding: var(--space-1) var(--space-2) var(--space-1);
	}
	.head-text {
		display: flex;
		flex-direction: column;
		min-width: 0;
	}
	.head-text strong {
		overflow-wrap: break-word;
	}
	.head-text small {
		color: var(--muted);
		font-size: var(--text-sm);
	}
	.sheet .mgroup {
		background: var(--ios-row);
		border-radius: calc(16px * var(--radius-scale, 1));
		overflow: hidden;
	}
	.sheet .mgroup :global([role^='menuitem']) {
		position: relative;
		border-radius: 0;
		padding-inline: var(--space-4);
	}
	.sheet .mgroup :global([role^='menuitem'] > svg) {
		order: 3;
		color: var(--text);
	}
	.sheet .mgroup :global([role^='menuitem'].danger > svg) {
		color: var(--error-text);
	}
	.sheet .mgroup :global([role^='menuitem'] + [role^='menuitem']::before) {
		content: '';
		position: absolute;
		top: 0;
		right: 0;
		left: var(--space-4);
		border-top: 1px solid var(--ios-sep);
	}
	.sheet .no-icon {
		display: none;
	}
	.chev {
		flex: none !important;
		display: inline-flex;
		color: var(--muted);
		transition: transform 0.15s;
	}
	.chev.open {
		transform: rotate(90deg);
	}
	.with {
		display: flex;
		flex-direction: column;
		margin: 2px 0 var(--space-1) 26px;
		padding-left: var(--space-1-5);
		border-left: 2px solid var(--ios-sep, var(--border));
	}
	.group {
		padding: var(--space-1-5) var(--space-2-5) 2px;
		font-size: var(--text-xs);
		letter-spacing: 0.06em;
		text-transform: uppercase;
		color: var(--muted);
	}
	.choice:has(.hint) {
		flex-wrap: wrap;
	}
	.choice .hint {
		flex-basis: 100%;
		color: var(--muted);
		font-size: var(--text-xs);
		white-space: normal;
		overflow-wrap: break-word;
	}
	.choice .note {
		color: var(--muted);
		font-size: var(--text-xs);
	}
	.always {
		display: flex;
		align-items: center;
		gap: var(--space-2);
		padding: var(--space-1-5) var(--space-2-5);
		font-size: var(--text-sm);
		color: var(--muted);
		cursor: pointer;
	}
	.always span {
		overflow-wrap: break-word;
		white-space: normal;
	}
	@media (prefers-reduced-motion: reduce) {
		.chev {
			transition: none;
		}
	}
	.no-icon {
		width: 17px;
		flex: none;
	}
</style>
