<script lang="ts">
	import FolderTree from './FolderTree.svelte';
	import { api, type FileEntry } from '#lib/api.ts';
	import { apiErrorText, t, i18n } from '#lib/i18n/index.svelte.ts';
	import { fileList } from '#lib/file-list.ts';
	import Icon, { type IconName } from '#lib/components/Icon.svelte';
	let {
		root,
		path = '',
		name,
		currentRoot,
		currentPath,
		showHidden,
		onopen,
		depth = 0,
		readOnly = false,
		icon,
		tile,
		detail,
	}: {
		root: string;
		path?: string;
		name: string;
		currentRoot: string;
		currentPath: string;
		showHidden: boolean;
		onopen: (root: string, path: string) => void;
		depth?: number;
		readOnly?: boolean;
		/** PLAN 69: symbol of a place in the window's side bar (top level only). */
		icon?: IconName;
		/** 1.43: the symbol sits filled on a coloured tile (iOS side bar). */
		tile?: 'blue' | 'grey' | 'teal';
		/** 1.43: a second line under the name (free space of a drive). */
		detail?: string;
	} = $props();
	// The free space is the description of the place, its name stays the name.
	const detailId = $props.id();
	let expanded = $state(false),
		entries = $state<FileEntry[]>([]),
		busy = $state(false),
		error = $state(''),
		reload = $state(0),
		limit = $state(100);
	$effect(() => {
		if (!expanded) return;
		reload;
		const controller = new AbortController();
		busy = true;
		error = '';
		api
			.get<FileEntry[]>('/files/list?' + new URLSearchParams({ root, path }), controller.signal)
			.then((result) => {
				if (!controller.signal.aborted) entries = result.filter((e) => e.dir);
			})
			.catch((err) => {
				if (!controller.signal.aborted) error = apiErrorText(err);
			})
			.finally(() => {
				if (!controller.signal.aborted) busy = false;
			});
		return () => controller.abort();
	});
	const folders = $derived(
		fileList(
			entries.filter((e) => showHidden || !e.name.startsWith('.')),
			'',
			'name',
			false,
			i18n.locale,
		),
	);
</script>

<div class="node">
	<div class="line" class:tiled={!!tile}>
		<button
			class="toggle"
			aria-expanded={expanded}
			aria-label={t(expanded ? 'files.collapseFolder' : 'files.expandFolder', { name })}
			onclick={() => (expanded = !expanded)}
			>{#if tile}<Icon name={expanded ? 'chevronDown' : 'chevronRight'} size={13} />{:else}{expanded
					? '▾'
					: '▸'}{/if}</button
		>
		<button
			class="name"
			class:current={root === currentRoot && path === currentPath}
			aria-current={root === currentRoot && path === currentPath ? 'location' : undefined}
			title={name}
			class:with-icon={!!icon}
			aria-label={detail ? name : undefined}
			aria-describedby={detail ? detailId : undefined}
			onclick={() => onopen(root, path)}
			>{#if icon && tile}<span class="tile {tile}" aria-hidden="true"
					><Icon name={icon} size={17} fill /></span
				><span class="label"
					>{name}{#if detail}<small class="detail" id={detailId}>{detail}</small>{/if}</span
				>{:else if icon}<Icon name={icon} size={17} /><span class="label">{name}</span
				>{:else}{name}{/if}</button
		>
		{#if readOnly}<span class="chip">{t('files.readOnly')}</span>{/if}
	</div>
	{#if expanded}
		<div class="children">
			{#if busy}<span role="status">{t('files.previewLoading')}</span>{:else if error}<p
					role="alert"
				>
					{error}<button class="btn" onclick={() => reload++}>{t('files.retryPreferences')}</button>
				</p>{:else}
				{#each folders.slice(0, limit) as folder (folder.name)}
					{#if depth < 64}<FolderTree
							{root}
							path={[path, folder.name].filter(Boolean).join('/')}
							name={folder.name}
							{currentRoot}
							{currentPath}
							{showHidden}
							{onopen}
							depth={depth + 1}
						/>{:else}<button
							class="name"
							onclick={() => onopen(root, [path, folder.name].filter(Boolean).join('/'))}
							>{folder.name}</button
						>{/if}
				{:else}<span class="muted">{t('files.noSubfolders')}</span>{/each}
				{#if folders.length > limit}<button class="btn" onclick={() => (limit += 100)}
						>{t('files.moreFolders', { count: folders.length - limit })}</button
					>{/if}
			{/if}
		</div>
	{/if}
</div>

<style>
	.line {
		display: flex;
		align-items: center;
		min-width: 0;
	}
	.line button,
	.name {
		border: 0;
		background: transparent;
		color: var(--text);
		font: inherit;
		cursor: pointer;
		border-radius: var(--radius-ctl);
		min-height: 38px;
		text-align: left;
	}
	.toggle {
		flex: none;
		width: 30px;
	}
	.name {
		flex: 1;
		min-width: 0;
		padding: var(--space-1);
		overflow-wrap: anywhere;
	}
	.name.with-icon {
		display: flex;
		align-items: center;
		gap: var(--space-2-5);
	}
	.with-icon .label {
		min-width: 0;
		overflow-wrap: anywhere;
	}
	.with-icon :global(svg) {
		flex: none;
		color: var(--muted);
	}
	.current,
	button:hover {
		background: var(--chip) !important;
	}
	/* 1.43: a top-level place like a row of the iOS side bar – the tile, the
	   name (and its second line), the expander at the end. */
	.tiled .toggle {
		order: 2;
		width: 28px;
		display: inline-grid;
		place-items: center;
		color: var(--muted);
	}
	.tiled .name {
		padding: var(--space-1-5) var(--space-2);
		min-height: 42px;
	}
	.tile {
		display: inline-grid;
		place-items: center;
		flex: none;
		width: 28px;
		height: 28px;
		border-radius: 8px;
		color: #fff;
		background-image: linear-gradient(180deg, rgb(255 255 255 / 0.28), rgb(0 0 0 / 0.12));
		box-shadow: inset 0 1px 0 rgb(255 255 255 / 0.3);
	}
	.with-icon .tile :global(svg) {
		color: #fff;
	}
	.tile.blue {
		background-color: #2f7ff0;
	}
	.tile.grey {
		background-color: #737a86;
	}
	.tile.teal {
		background-color: #1c9a8f;
	}
	.label {
		display: flex;
		flex-direction: column;
	}
	.detail {
		color: var(--muted);
		font-size: var(--text-sm);
		font-weight: 400;
	}
	.children {
		margin-left: 14px;
		border-left: 1px solid var(--border);
		padding-left: 3px;
	}
	.children > span {
		font-size: var(--text-sm);
	}
	.node {
		min-width: 0;
	}
	p {
		overflow-wrap: anywhere;
	}
</style>
