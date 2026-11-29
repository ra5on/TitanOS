<script lang="ts">
	// 1.47 (§127, draft Entwuerfe/127-ios/bilder/settings-desktop.png): the
	// NAS beside the settings – its name and the account, the facts (version,
	// device, address, running for), locking, logging out, restarting and
	// shutting down, the live values as bars and what is still to do. On the
	// phone (settings-phone.png) only the card with the NAS, the buttons and
	// what is to do: the bars are the program Live-Nutzung's.
	// Only answers the NAS already gives; an account without the admin role
	// sees no volumes and cannot restart or shut down.
	import { onMount } from 'svelte';
	import Icon from '#lib/components/Icon.svelte';
	import PowerDialog from '#lib/components/PowerDialog.svelte';
	import { inWindow } from '#lib/desktop/frame.ts';
	import { t, type MessageKey } from '#lib/i18n/index.svelte.ts';
	import { formatBytes, formatDuration, formatPercent, osVersion } from '#lib/format.ts';
	import { live, watchLive } from '#lib/live-usage.svelte.ts';
	import { lock } from '#lib/lock.svelte.ts';
	import { logout, session } from '#lib/session.svelte.ts';
	import { system } from '#lib/system.svelte.ts';
	import SettingsTodo from './SettingsTodo.svelte';

	let {
		admin,
		phone = false,
		prefix = 'nas',
	}: { admin: boolean; phone?: boolean; prefix?: string } = $props();

	const info = $derived(system.info);
	const user = $derived(session.data?.user);
	const address = $derived(info?.network?.ipv4?.split('/')[0] ?? '');
	const device = $derived(info?.inventory?.mainboard?.trim() || info?.cpu?.model || '');
	const v = $derived(live.value);
	let power = $state<'restart' | 'shutdown' | null>(null);

	onMount(() => (phone ? undefined : watchLive(false)));

	// In a window the desktop shows the dialog: it has to stay while the NAS prepares.
	function askPower(action: 'restart' | 'shutdown') {
		if (inWindow)
			window.parent.postMessage({ type: 'titanos-desk-dialog', dialog: action }, location.origin);
		else power = action;
	}

	type Bar = { id: string; label: string; value: string; percent: number };
	const bars = $derived.by((): Bar[] => {
		if (!v) return [];
		const out: Bar[] = [];
		if (admin && v.storageTotal)
			out.push({
				id: 'storage',
				label: t('live.storage'),
				value: t('start.usedOf', {
					used: formatBytes(v.storageUsed),
					total: formatBytes(v.storageTotal),
				}),
				percent: (v.storageUsed / v.storageTotal) * 100,
			});
		if (v.memoryTotal)
			out.push({
				id: 'memory',
				label: t('settings147.memory'),
				value: t('start.usedOf', {
					used: formatBytes(v.memoryUsed),
					total: formatBytes(v.memoryTotal),
				}),
				percent: (v.memoryUsed / v.memoryTotal) * 100,
			});
		out.push({
			id: 'cpu',
			label: t('settings147.cpu'),
			value: formatPercent(v.cpu),
			percent: v.cpu,
		});
		if (v.temperature !== null) {
			const c = Math.round(v.temperature);
			// The words say the state, the colour only follows them.
			const state: MessageKey =
				c >= 80
					? 'settings147.temp.hot'
					: c >= 65
						? 'settings147.temp.warm'
						: 'settings147.temp.ok';
			out.push({
				id: 'temp',
				label: t('overview.temperature'),
				value: `${t(state)} · ${c} °C`,
				percent: Math.min(100, Math.max(0, c)),
			});
		}
		return out;
	});
	const tone = (bar: Bar) =>
		bar.id === 'temp'
			? bar.percent >= 80
				? 'bad'
				: bar.percent >= 65
					? 'warn'
					: 'ok'
			: bar.percent >= 90
				? 'bad'
				: bar.percent >= 75
					? 'warn'
					: bar.id;
</script>

<div class="nas" class:phone id={prefix}>
	{#if phone}
		<a class="card link" href="/settings/about">
			<span class="tile" aria-hidden="true"><Icon name="home" size={26} fill /></span>
			<span class="who">
				<span class="name">{info?.hostname ?? ''}</span>
				<span class="sub"
					>{[info ? `TitanOS ${osVersion(info.version)}` : '', address]
						.filter(Boolean)
						.join(' · ')}</span
				>
			</span>
			<span class="chev" aria-hidden="true"><Icon name="chevronRight" size={16} /></span>
		</a>
		<!-- §121: the phone's tab "Konto" leads here – the own account right below the NAS. -->
		{#if user}<a class="card link account" href="/account">
				<span class="tile person" aria-hidden="true"><Icon name="person" size={22} fill /></span>
				<span class="who">
					<span class="name small">{user.name}</span>
					<span class="sub"
						>{t(`role.${user.role}` as MessageKey)} · {t('settings147.account')}</span
					>
				</span>
				<span class="chev" aria-hidden="true"><Icon name="chevronRight" size={16} /></span>
			</a>{/if}
	{:else}
		<div class="card">
			<span class="tile" aria-hidden="true"><Icon name="home" size={26} fill /></span>
			<span class="who">
				<span class="name">{info?.hostname ?? ''}</span>
				{#if user}<span class="sub">{t(`role.${user.role}` as MessageKey)} · {user.name}</span>{/if}
			</span>
		</div>

		{#if info}
			<dl class="facts">
				<div>
					<dt>{t('settings147.version')}</dt>
					<dd>TitanOS {osVersion(info.version)}</dd>
				</div>
				{#if device}<div>
						<dt>{t('settings147.device')}</dt>
						<dd>{device}</dd>
					</div>{/if}
				{#if address}<div>
						<dt>{t('settings147.address')}</dt>
						<dd>{address}</dd>
					</div>{/if}
				<div>
					<dt>{t('settings147.running')}</dt>
					<dd>{formatDuration(info.uptimeSeconds)}</dd>
				</div>
			</dl>
		{/if}
	{/if}

	<div class="actions">
		<button type="button" class="btn pill" onclick={() => void lock()}
			><Icon name="lock" size={16} />{t('desktop.menu.lock')}</button
		>
		<button type="button" class="btn pill" onclick={() => void logout()}
			><Icon name="logout" size={16} />{t('desktop.menu.logout')}</button
		>
		{#if admin}
			<button type="button" class="btn pill" onclick={() => askPower('restart')}
				><Icon name="restart" size={16} />{t('settings147.restart')}</button
			>
			<button type="button" class="btn pill danger-text" onclick={() => askPower('shutdown')}
				><Icon name="power" size={16} />{t('settings147.shutdown')}</button
			>
		{/if}
	</div>

	{#if !phone && bars.length}
		<div class="nas-bars">
			{#each bars as bar (bar.id)}
				<div class="nas-bar">
					<div class="nas-bar-head">
						<span>{bar.label}</span><b>{bar.value}</b>
					</div>
					<div
						class="nas-track"
						role="meter"
						aria-label={bar.label}
						aria-valuemin="0"
						aria-valuemax="100"
						aria-valuenow={Math.round(bar.percent)}
						aria-valuetext={bar.value}
					>
						<span class="nas-fill {tone(bar)}" style:width="{Math.max(2, bar.percent)}%"></span>
					</div>
				</div>
			{/each}
			<a class="more" href="/tools/taskmanager">{t('settings147.liveOpen')} ›</a>
		</div>
	{/if}

	<SettingsTodo {admin} compact={!phone} prefix="{prefix}-todo" />
</div>
{#if power}<PowerDialog action={power} onclose={() => (power = null)} />{/if}

<style>
	.nas {
		display: flex;
		flex-direction: column;
		gap: var(--space-4);
		min-width: 0;
	}
	.card,
	.facts,
	.nas-bars {
		border-radius: var(--srow-radius, 14px);
		background: var(--srow-bg, var(--surface));
		border: 1px solid var(--srow-border, var(--border));
	}
	.card {
		display: flex;
		align-items: center;
		gap: var(--space-3);
		padding: var(--space-3) var(--space-4);
		color: inherit;
		text-decoration: none;
		min-width: 0;
	}
	.card.link:hover,
	.card.link:focus-visible {
		background: var(--srow-hover, var(--surface-2));
	}
	.tile {
		flex: none;
		display: grid;
		place-items: center;
		width: 52px;
		height: 52px;
		border-radius: 14px;
		color: #fff;
		background: linear-gradient(180deg, #3d9bff, #0a6cff);
	}
	.tile.person {
		width: 40px;
		height: 40px;
		border-radius: 11px;
		background: linear-gradient(180deg, #5ac8fa, #0a84ff);
	}
	.name.small {
		font-size: 1.0625rem;
		font-weight: 600;
	}
	.who {
		display: flex;
		flex-direction: column;
		gap: 2px;
		min-width: 0;
		flex: 1 1 auto;
	}
	.name {
		font-size: 1.25rem;
		font-weight: 700;
		letter-spacing: -0.01em;
		overflow-wrap: break-word;
	}
	.sub {
		color: var(--muted);
		overflow-wrap: break-word;
	}
	.chev {
		flex: none;
		display: inline-flex;
		color: var(--muted);
	}
	.facts {
		margin: 0;
		padding: 0 var(--space-4);
	}
	.facts > div {
		display: flex;
		flex-wrap: wrap;
		justify-content: space-between;
		gap: 2px var(--space-3);
		padding: var(--space-3) 0;
		border-top: 1px solid var(--srow-sep, var(--border));
	}
	.facts > div:first-child {
		border-top: 0;
	}
	.facts dt {
		color: var(--muted);
	}
	.facts dd {
		margin: 0 0 0 auto;
		font-weight: 600;
		text-align: right;
		overflow-wrap: break-word;
		min-width: 0;
	}
	.actions {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-2);
	}
	/* On the phone two buttons a row, each as wide as the other. */
	.phone .actions {
		display: grid;
		grid-template-columns: repeat(2, minmax(0, 1fr));
	}
	.phone .btn.pill {
		white-space: normal;
		text-align: center;
		justify-content: center;
		height: auto;
		min-height: 44px;
	}
	.btn.pill {
		border-radius: 999px;
		gap: 6px;
	}
	.danger-text {
		color: var(--danger-text, var(--danger));
	}
	.nas-bars {
		display: flex;
		flex-direction: column;
		gap: var(--space-3);
		padding: var(--space-3) var(--space-4);
	}
	.nas-bar-head {
		display: flex;
		flex-wrap: wrap;
		justify-content: space-between;
		gap: 2px var(--space-3);
		margin-bottom: 6px;
	}
	.nas-bar-head span {
		color: var(--muted);
	}
	.nas-bar-head b {
		font-weight: 600;
		margin-left: auto;
		text-align: right;
	}
	.nas-track {
		height: 6px;
		border-radius: 999px;
		background: var(--track, color-mix(in srgb, var(--text) 14%, transparent));
		overflow: hidden;
	}
	.nas-fill {
		display: block;
		height: 100%;
		border-radius: inherit;
		background: var(--accent);
	}
	.nas-fill.storage {
		background: var(--orange, #ff9f0a);
	}
	.nas-fill.cpu,
	.nas-fill.ok {
		background: var(--success, #34c759);
	}
	.nas-fill.warn {
		background: var(--warning, #ff9f0a);
	}
	.nas-fill.bad {
		background: var(--danger, #ff3b30);
	}
	.more {
		color: var(--accent-text, var(--accent));
		text-decoration: none;
		font-weight: 600;
	}
	.more:hover,
	.more:focus-visible {
		text-decoration: underline;
	}
	/* Above the list in a narrower window: the facts and the bars side by side. */
	@container settings-content (min-width: 34rem) and (max-width: 60rem) {
		.nas:not(.phone) {
			display: grid;
			grid-template-columns: repeat(2, minmax(0, 1fr));
			align-items: start;
		}
		.nas:not(.phone) > :is(.card, .actions, :global(.sgroup)) {
			grid-column: 1 / -1;
		}
		.nas:not(.phone) > .actions {
			order: 1;
		}
		.nas:not(.phone) > :is(.facts, .nas-bars) {
			order: 2;
		}
		.nas:not(.phone) > :global(.sgroup) {
			order: 3;
		}
	}
	@media (prefers-reduced-motion: no-preference) {
		.nas-fill {
			transition: width 0.4s ease;
		}
	}
</style>
