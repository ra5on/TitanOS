<script lang="ts">
	// 1.98 (owner 10.12.2026: Nod updates separately from TitanOS): the line
	// "Nod x verfügbar" of the signed Nod channel with Prüfen, Installieren
	// (a copy of every Nod's database first, the Nods show their progress)
	// and the automatic update (off by default). In the Nod switch of an
	// account and in Einstellungen › Updates; administrators only. As a
	// group (Einstellungen › Nod) grouped rows of the iOS look (2.02).
	import { api } from '../api.ts';
	import { apiErrorText, t } from '../i18n/index.svelte.ts';
	import SettingGroup from '../components/settings/SettingGroup.svelte';
	import SettingRow from '../components/settings/SettingRow.svelte';
	import type { Channel } from './nod.ts';

	let {
		onchange,
		inUse = false,
		group = false,
	}: { onchange?: () => void; inUse?: boolean; group?: boolean } = $props();
	let channel = $state<Channel | null>(null),
		busy = $state(false),
		error = $state('');

	type Info = { available?: boolean; channel?: Channel; accounts?: unknown[] };
	function take(v: Info | null | undefined) {
		// inUse: only where an account has a Nod (Einstellungen › Updates).
		const used = !inUse || (Array.isArray(v?.accounts) && v.accounts.length > 0);
		channel =
			used && v?.available && v.channel && typeof v.channel.current === 'string' ? v.channel : null;
	}
	$effect(() => {
		api.get<Info>('/nod').then(take, () => (channel = null));
	});
	async function run(path: string, body: Record<string, unknown>, method: 'post' | 'put' = 'post') {
		busy = true;
		error = '';
		try {
			take(method === 'post' ? await api.post<Info>(path, body) : await api.put<Info>(path, body));
			onchange?.();
		} catch (e) {
			error = apiErrorText(e);
		} finally {
			busy = false;
		}
	}
	const checked = $derived.by(() => {
		const d = channel?.checked ? new Date(channel.checked) : null;
		return d && !isNaN(d.getTime()) && d.getFullYear() > 2000 ? d.toLocaleString() : '';
	});
</script>

{#snippet line(channel: Channel)}
	<div class="nod-channel" data-nod-channel>
		{#if channel.available}
			<p class="line" role="status" data-nod-available>
				<b>{t('nod198.channel.available', { version: channel.available })}</b>
				<span class="muted">{t('nod198.channel.current', { version: channel.current })}</span>
			</p>
			<p class="muted small">{t('nod198.channel.installHint')}</p>
		{:else}
			<p class="line" role="status">
				{t('nod198.channel.upToDate', { version: channel.current })}
			</p>
		{/if}
		{#if channel.error}<p class="notice-warn small">
				{t('nod198.channel.error', { error: channel.error })}
			</p>{/if}
		{#if checked}<p class="muted small">{t('nod198.channel.checked', { time: checked })}</p>{/if}
		<div class="actions">
			{#if channel.available}
				<button
					type="button"
					class="btn btn-primary"
					disabled={busy}
					onclick={() => void run('/nod/channel/install', {})}
					>{t('nod198.channel.install', { version: channel.available })}</button
				>
			{/if}
			<button
				type="button"
				class="btn"
				disabled={busy}
				onclick={() => void run('/nod/channel/check', {})}>{t('nod198.channel.check')}</button
			>
		</div>
		<label class="auto">
			<input
				type="checkbox"
				class="switch"
				role="switch"
				checked={channel.auto}
				disabled={busy}
				onchange={(e) => void run('/nod/channel', { auto: e.currentTarget.checked }, 'put')}
			/>
			<span>{t('nod198.channel.auto')}</span>
		</label>
		{#if error}<p class="notice-error small" role="alert">{error}</p>{/if}
	</div>
{/snippet}

{#snippet grouped(channel: Channel)}
	<SettingGroup id="nod-updates" title={t('nod198.channel.title')} desc={t('nod198.channel.hint')}>
		<SettingRow
			icon="download"
			title={channel.available
				? t('nod198.channel.available', { version: channel.available })
				: t('nod198.channel.upToDate', { version: channel.current })}
		>
			{#snippet description()}
				<div class="desc" data-nod-channel role="status">
					{#if channel.available}
						<p>{t('nod198.channel.current', { version: channel.current })}</p>
						<p>{t('nod198.channel.installHint')}</p>
					{/if}
					{#if checked}<p>{t('nod198.channel.checked', { time: checked })}</p>{/if}
					{#if channel.error}<p class="notice-warn small">
							{t('nod198.channel.error', { error: channel.error })}
						</p>{/if}
				</div>
			{/snippet}
			{#snippet control()}
				{#if channel.available}
					<button
						type="button"
						class="btn btn-primary"
						disabled={busy}
						onclick={() => void run('/nod/channel/install', {})}
						>{t('nod198.channel.install', { version: channel.available })}</button
					>
				{/if}
				<button
					type="button"
					class="btn"
					disabled={busy}
					onclick={() => void run('/nod/channel/check', {})}>{t('nod198.channel.check')}</button
				>
			{/snippet}
		</SettingRow>
		<SettingRow icon="refresh" title={t('nod198.channel.auto')} for="nod-channel-auto">
			{#snippet control()}
				<input
					id="nod-channel-auto"
					type="checkbox"
					class="switch"
					role="switch"
					checked={channel.auto}
					disabled={busy}
					onchange={(e) => void run('/nod/channel', { auto: e.currentTarget.checked }, 'put')}
				/>
			{/snippet}
		</SettingRow>
	</SettingGroup>
	{#if error}<p class="notice-error small" role="alert">{error}</p>{/if}
{/snippet}

{#if channel}
	{#if group}
		{@render grouped(channel)}
	{:else}
		{@render line(channel)}
	{/if}
{/if}

<style>
	.desc p {
		margin: 0;
		overflow-wrap: anywhere;
	}
	.nod-channel {
		display: grid;
		gap: var(--space-1-5);
	}
	.nod-channel p {
		margin: 0;
		overflow-wrap: anywhere;
	}
	.line {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-2);
	}
	.actions {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-2);
	}
	.auto {
		display: flex;
		align-items: center;
		gap: var(--space-2);
	}
</style>
