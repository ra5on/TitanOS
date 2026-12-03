<script lang="ts">
	// 1.44 (§127, draft vm-desktop): the head of a VM – its tile, name with
	// the way to all its settings, the state as symbol and word with its
	// figures (cores, memory, disks, address), the description and the
	// actions as pills.
	import type { VM } from '#lib/api.ts';
	import { api } from '#lib/api.ts';
	import Icon, { type IconName } from '#lib/components/Icon.svelte';
	import { formatBytes, formatDuration } from '#lib/format.ts';
	import { t } from '#lib/i18n/index.svelte.ts';
	import { poll } from '#lib/poll.ts';
	import { vmLabel } from '#lib/vm-name.ts';
	import VmButtons from './VmButtons.svelte';
	import type { VmsPage } from './vms-page.svelte.ts';

	let { p, current }: { p: VmsPage; current: VM } = $props();
	const running = $derived(current.state === 'running');
	// While the screen is shown the head takes one line, so the picture keeps its room.
	const compact = $derived(p.tab === 'screen');
	const TILE: Record<VM['template'], { icon: IconName; colors: string }> = {
		windows: { icon: 'windows', colors: '#4a93ff, #2f6fdc' },
		linux: { icon: 'linux', colors: '#4a93ff, #4f5bd5' },
		other: { icon: 'monitor', colors: '#8e8e93, #636366' },
	};
	const tile = $derived(TILE[current.template] ?? TILE.other);

	// The first address, asked like the settings do (titand caches it 20 s).
	let address = $state('');
	$effect(() => {
		const name = current.name;
		address = '';
		if (!running) return;
		return poll(
			async () => {
				try {
					const result = await api.get<{ addresses: string[] }>(
						`/vms/${encodeURIComponent(name)}/addresses`,
					);
					if (name === current.name) address = result.addresses[0] ?? '';
				} catch {
					address = '';
				}
			},
			{ interval: 30000 },
		);
	});
	const since = $derived.by(() => {
		const at = new Date(current.since).getTime();
		return running && at > 0 ? formatDuration(Math.max(0, (Date.now() - at) / 1000)) : '';
	});
	const figures = $derived(
		[
			t('vmhw.cores', { count: current.vcpus }),
			formatBytes(current.memoryMiB * 1024 * 1024),
			current.disks.length
				? formatBytes(current.disks.reduce((sum, disk) => sum + disk.sizeBytes, 0))
				: '',
			address,
		]
			.filter(Boolean)
			.join(' · '),
	);
</script>

<div class="vm-head" class:compact>
	<div class="who">
		{#if !compact}<span class="tile" style:--tile={tile.colors} aria-hidden="true"
				><Icon name={tile.icon} size={36} fill /></span
			>{/if}
		<div class="text">
			<div class="name-line">
				<span class="name" aria-hidden="true">{vmLabel(current)}</span>
				<a
					class="edit"
					href="/vms/edit?vm={encodeURIComponent(current.name)}"
					aria-label={t('vmpage.editName', { name: vmLabel(current) })}
					title={t('vms.edit')}><Icon name="edit" size={16} /></a
				>
			</div>
			<div class="state-line">
				<span class="state" class:on={running}
					><Icon name={running ? 'play' : 'stop'} size={13} fill />{running
						? since
							? t('vmpage.runningSince', { time: since })
							: t('vmpage.running')
						: t(`vms.state.${current.state}`)}</span
				>
				{#if current.autostart}<span class="tag">{t('vmnew.autostart')}</span>{/if}
				{#if !compact}<span class="figures">{figures}</span>{/if}
			</div>
			{#if current.description && !compact}<p class="description">{current.description}</p>{/if}
		</div>
	</div>
	<VmButtons {p} {current} />
</div>

<style>
	.vm-head {
		display: flex;
		flex-direction: column;
		gap: var(--space-3);
		min-width: 0;
	}
	.who {
		display: flex;
		align-items: center;
		gap: var(--space-4);
		min-width: 0;
	}
	.tile {
		display: grid;
		place-items: center;
		flex: none;
		width: 64px;
		height: 64px;
		border-radius: 18px;
		color: #fff;
		background: linear-gradient(160deg, var(--tile));
		box-shadow: inset 0 1px 0 rgb(255 255 255 / 0.3);
	}
	.text {
		display: flex;
		flex-direction: column;
		gap: var(--space-1);
		min-width: 0;
	}
	.name-line {
		display: flex;
		align-items: center;
		gap: var(--space-2);
		min-width: 0;
	}
	.name {
		font-size: 1.6rem;
		font-weight: 700;
		line-height: 1.2;
		overflow-wrap: break-word;
		min-width: 0;
	}
	.edit {
		display: inline-grid;
		place-items: center;
		flex: none;
		width: 32px;
		height: 32px;
		border-radius: 50%;
		color: var(--muted);
	}
	.edit:hover {
		background: var(--ios-fill, var(--chip));
		color: var(--text);
	}
	.state-line {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: var(--space-1) var(--space-3);
		color: var(--muted);
	}
	.state {
		display: inline-flex;
		align-items: center;
		gap: var(--space-1-5);
		color: var(--muted);
	}
	.state.on {
		color: var(--ok-text);
	}
	.tag {
		font-size: var(--text-sm);
	}
	.description {
		margin: 0;
		color: var(--muted);
	}
	.compact {
		flex-direction: row;
		flex-wrap: wrap;
		align-items: center;
		justify-content: space-between;
		gap: var(--space-2) var(--space-4);
	}
	.compact .name {
		font-size: var(--text-lg);
	}
	@media (max-width: 600px) {
		.vm-head:not(.compact) .who {
			flex-direction: column;
			text-align: center;
		}
		.vm-head:not(.compact) :is(.name-line, .state-line) {
			justify-content: center;
		}
		.vm-head:not(.compact) :global(.pills) {
			justify-content: center;
		}
	}
	/* 1.81 (mobile review): by touch the pencil takes 44 × 44 px, the line keeps its height. */
	@media (pointer: coarse) {
		.edit {
			width: 44px;
			height: 44px;
			margin: -6px;
		}
	}
</style>
