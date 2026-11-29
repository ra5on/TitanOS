<script lang="ts">
	// PLAN 67-1: Docker › Images. Which images are on the NAS, how big, which
	// app uses them; unused ones can go one by one or all at once. Images in
	// use are never offered for deletion (the NAS refuses them too).
	import BreakName from '#lib/components/BreakName.svelte';
	import PageHead from '#lib/components/PageHead.svelte';
	import SettingGroup from '#lib/components/settings/SettingGroup.svelte';
	import SettingRow from '#lib/components/settings/SettingRow.svelte';
	import StatusBar from '#lib/components/explorer/StatusBar.svelte';
	import Dialog from '#lib/components/Dialog.svelte';
	import EmptyState from '#lib/components/EmptyState.svelte';
	import Icon from '#lib/components/Icon.svelte';
	import { api } from '#lib/api.ts';
	import { apiErrorText, i18n, t } from '#lib/i18n/index.svelte.ts';
	import { formatBytes } from '#lib/format.ts';
	import {
		createdDate,
		deletedCount,
		freed,
		imageName,
		loadImages,
		protectedKey,
		relativeDate,
		sumSize,
		unusedImages,
		usedByText,
		type DockerImage,
		type ImageTotals,
		type PruneResult,
	} from '#lib/docker-resources.ts';

	let images = $state<DockerImage[]>([]);
	let totals = $state<ImageTotals | null>(null);
	let loading = $state(true);
	let error = $state('');
	let message = $state('');
	let query = $state('');
	let busy = $state(false);
	let remove = $state<DockerImage | null>(null);
	let prune = $state(false);

	async function load() {
		try {
			({ images, totals } = await loadImages());
		} catch (err) {
			error = apiErrorText(err, { detail: true });
		} finally {
			loading = false;
		}
	}
	$effect(() => {
		void load();
	});

	const unused = $derived(unusedImages(images));
	// What deleting frees, without layers shared with other images (titand's count first).
	const unusedSize = $derived(
		totals?.unusedCount === unused.length
			? totals.unusedSize
			: unused.reduce((s, i) => s + freed(i), 0),
	);
	const total = $derived(sumSize(images));
	// Used first (by name), then the unused ones: they are what one acts on.
	const shown = $derived(
		images
			.filter((i) => {
				const q = query.trim().toLowerCase();
				if (!q) return true;
				return (
					i.repoTags.some((tag) => tag.toLowerCase().includes(q)) ||
					usedByText(i.usedBy).toLowerCase().includes(q) ||
					i.id.includes(q)
				);
			})
			.sort(
				(a, b) =>
					Number(!a.usedBy.length) - Number(!b.usedBy.length) ||
					Number(!!a.protected) - Number(!!b.protected) ||
					(a.repoTags[0] ?? '~').localeCompare(b.repoTags[0] ?? '~'),
			),
	);

	function label(image: DockerImage) {
		const n = imageName(image);
		return n.repo ? `${n.repo}${n.tag ? ':' + n.tag : ''}` : t('dres.noName');
	}

	async function eraseOne() {
		if (!remove) return;
		busy = true;
		error = '';
		message = '';
		const gone = remove;
		try {
			await api.delete(`/docker/images/${encodeURIComponent(gone.id)}`);
			message = t('dres.images.deleted', { size: formatBytes(freed(gone)) });
			remove = null;
		} catch (err) {
			error = apiErrorText(err, { detail: true });
			remove = null;
		} finally {
			busy = false;
			await load();
		}
	}

	async function eraseUnused() {
		busy = true;
		error = '';
		message = '';
		try {
			const res = await api.post<PruneResult>('/docker/images/prune', { unused: true });
			message = t('dres.cleanup.doneCount', {
				count: deletedCount(res) ?? unused.length,
				size: formatBytes(res?.reclaimed ?? unusedSize),
			});
			if (res?.failed?.length)
				error = t('dres.failed', { names: res.failed.map((f) => f.id).join(', ') });
		} catch (err) {
			error = apiErrorText(err, { detail: true });
		} finally {
			prune = false;
			busy = false;
			await load();
		}
	}
</script>

<PageHead title={t('dres.images.title')}>
	<p>{t('dres.images.intro')}</p>
</PageHead>

{#if error}<p class="notice-error" role="alert">{error}</p>{/if}
{#if message}<p class="notice-ok" role="status">{message}</p>{/if}

{#if loading}
	<p class="muted" role="status">{t('common.loading')}</p>
{:else if !images.length && !error}
	<EmptyState title={t('dres.images.empty')} text={t('dres.images.emptyText')} />
{:else if images.length}
	<!-- PLAN 78-5: what can go is one row with its button; the list stands
	     under a plain heading and keeps the table's own surface. -->
	{#if unused.length}
		<SettingGroup>
			<SettingRow
				icon="trash"
				id="images-unused"
				title={unused.length === 1
					? t('dres.images.unusedOne')
					: t('dres.images.unusedTitle', { count: unused.length })}
				desc={t('dres.images.unusedText', { size: formatBytes(unusedSize) })}
			>
				{#snippet control()}<button
						type="button"
						class="btn btn-primary"
						disabled={busy}
						onclick={() => (prune = true)}
						>{t('dres.images.deleteUnused', { size: formatBytes(unusedSize) })}</button
					>{/snippet}
			</SettingRow>
		</SettingGroup>
	{/if}

	<SettingGroup
		title={t('dres.images.title')}
		id="images-list"
		desc={t('dres.images.count', { count: images.length, size: formatBytes(total) })}
	>
		{#snippet tools()}
			<label class="search">
				<Icon name="search" size={14} />
				<span class="sr-only">{t('dres.images.search')}</span>
				<input
					class="field"
					type="search"
					placeholder={t('dres.images.search')}
					bind:value={query}
				/>
			</label>
		{/snippet}
		{#if shown.length}
			<div class="tile ui-card">
				<div class="table-wrap">
					<table class="data-table resources">
						<thead>
							<tr>
								<th scope="col">{t('dres.col.name')}</th>
								<th scope="col" class="num">{t('dres.col.size')}</th>
								<th scope="col" class="used">{t('dres.col.usedBy')}</th>
								<th scope="col" class="created">{t('dres.col.created')}</th>
								<th scope="col"><span class="sr-only">{t('ui.more')}</span></th>
							</tr>
						</thead>
						<tbody>
							{#each shown as image (image.id)}
								{@const n = imageName(image)}
								{@const used = usedByText(image.usedBy)}
								{@const free = !used && !image.protected}
								<tr class:unused={free}>
									<td class="name">
										{#if n.repo}<strong><BreakName text={n.repo} image /></strong>
											{#if n.tag}<span class="tag">{n.tag}</span>{/if}
										{:else}<strong>{t('dres.noName')}</strong>
											<span class="tag mono">{n.tag}</span>{/if}
										{#if image.protected}<span
												class="chip info"
												title={t(protectedKey(image.protected))}
												><Icon name="lock" size={11} />{t('dres.protectedChip')}</span
											>{/if}
										<span class="sub narrow"
											>{#if used}<BreakName text={used} />{:else}{t('dres.unused')}{/if}</span
										>
									</td>
									<td class="num">{formatBytes(image.size)}</td>
									<td class="used" class:muted={!used}
										>{#if used}<BreakName text={used} />{:else}{image.protected
												? t(protectedKey(image.protected))
												: t('dres.unused')}{/if}</td
									>
									<td class="created">{relativeDate(createdDate(image.created), i18n.locale)}</td>
									<td class="actions">
										{#if free}
											<button
												type="button"
												class="btn btn-danger-outline small"
												disabled={busy}
												aria-label={t('dres.deleteNamed', { name: label(image) })}
												onclick={() => (remove = image)}>{t('dres.delete')}</button
											>
										{:else}
											<span class="sr-only">{t('dres.inUse')}</span>
										{/if}
									</td>
								</tr>
							{/each}
						</tbody>
					</table>
				</div>
			</div>
		{:else}
			<p class="muted none">{t('dres.images.noMatch')}</p>
		{/if}
	</SettingGroup>
	<StatusBar label={t('dres.statusBar')}>
		<span>{t('dres.images.count', { count: images.length, size: formatBytes(total) })}</span>
		<span class:warn={unused.length > 0}
			>{t('dres.statUnused')} <b>{unused.length}</b>{#if unused.length}
				· {formatBytes(unusedSize)}{/if}</span
		>
	</StatusBar>
{/if}

{#if remove}
	<Dialog title={t('dres.images.deleteTitle')} locked={busy} onclose={() => (remove = null)}>
		<p>{t('dres.images.deleteText', { name: label(remove), size: formatBytes(freed(remove)) })}</p>
		<div class="dialog-actions">
			<button type="button" class="btn" disabled={busy} onclick={() => (remove = null)}
				>{t('common.cancel')}</button
			><button type="button" class="btn btn-danger" disabled={busy} onclick={eraseOne}
				>{t('dres.delete')}</button
			>
		</div>
	</Dialog>
{/if}

{#if prune}
	<Dialog title={t('dres.images.pruneTitle')} locked={busy} onclose={() => (prune = false)}>
		<p>
			{t('dres.images.pruneText', { count: unused.length, size: formatBytes(unusedSize) })}
		</p>
		<ul class="names">
			{#each unused as image (image.id)}<li>
					<span class="mono">{label(image)}</span>
					<span class="muted">{formatBytes(freed(image))}</span>
				</li>{/each}
		</ul>
		<div class="dialog-actions">
			<button type="button" class="btn" disabled={busy} onclick={() => (prune = false)}
				>{t('common.cancel')}</button
			><button type="button" class="btn btn-danger" disabled={busy} onclick={eraseUnused}
				>{t('dres.delete')}</button
			>
		</div>
	</Dialog>
{/if}

<style>
	.table-wrap {
		container: docker-resources / inline-size;
		min-width: 0;
	}
	.resources td.name,
	.resources .used {
		overflow-wrap: anywhere;
		white-space: normal;
	}

	.search {
		position: relative;
		display: flex;
		align-items: center;
		color: var(--muted);
	}
	.search :global(svg) {
		position: absolute;
		left: 10px;
		pointer-events: none;
	}
	.search input {
		width: min(260px, 60vw);
		min-height: 32px;
		padding-left: 30px;
		font-size: var(--text-base);
	}
	.name .chip {
		margin-left: var(--space-1-5);
	}
	.name strong {
		font-weight: 600;
		overflow-wrap: anywhere;
	}
	.tag {
		color: var(--muted);
		margin-left: var(--space-1);
		overflow-wrap: anywhere;
	}
	.unused .num,
	.unused .created {
		color: var(--muted);
	}
	.actions {
		width: 1%;
		white-space: nowrap;
		text-align: right;
	}
	.small {
		min-height: 30px;
		padding: 0 var(--space-2-5);
		font-size: var(--text-base);
	}
	.none {
		margin: 0;
		padding: var(--space-2) 0;
	}
	.narrow {
		display: none;
	}
	.names {
		margin: var(--space-2) 0 0;
		padding: 0;
		list-style: none;
		max-height: 220px;
		overflow: auto;
		display: flex;
		flex-direction: column;
		gap: var(--space-1);
	}
	.names li {
		display: flex;
		justify-content: space-between;
		gap: var(--space-3);
		font-size: var(--text-base);
	}
	.names .mono {
		overflow-wrap: anywhere;
	}
	.dialog-actions {
		margin-top: var(--space-4);
	}
	@container docker-resources (max-width: 40rem) {
		.resources .created {
			display: none;
		}
	}
	@container docker-resources (max-width: 30rem) {
		.resources .used {
			display: none;
		}
		.narrow {
			display: block;
		}
	}
</style>
