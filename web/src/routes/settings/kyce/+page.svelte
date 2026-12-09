<script lang="ts">
	// Einstellungen › Kyce (docs/KYCE.md): what administrators set for Kyce on
	// the whole NAS – the models of the NAS's Ollama app, whose Kyce answers
	// Home Assistant, and the emergency stop for all accounts. Since 1.94 the
	// person's own choices, approvals and trash live in Kyce's window
	// (/kyce?settings=…); this address leads there for everyone else and for
	// the link of an approval push (?approval=<id>).
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { api } from '#lib/api.ts';
	import Dialog from '#lib/components/Dialog.svelte';
	import PageHead from '#lib/components/PageHead.svelte';
	import SettingGroup from '#lib/components/settings/SettingGroup.svelte';
	import SettingRow from '#lib/components/settings/SettingRow.svelte';
	import { apiErrorText, t } from '#lib/i18n/index.svelte.ts';
	import KyceModels from '#lib/kyce-app/KyceModels.svelte';
	import { emptyModels, type Models } from '#lib/kyce-app/kyce-app.ts';
	import { session } from '#lib/session.svelte.ts';

	const role = $derived(session.data?.user?.role ?? '');
	const admin = $derived(['owner', 'admin'].includes(role));
	// A push about an approval links here (titand); the card is in Kyce now.
	$effect(() => {
		const approval = page.url.searchParams.get('approval');
		if (approval)
			void goto('/kyce?settings=approvals&approval=' + encodeURIComponent(approval), {
				replaceState: true,
			});
		else if (role && !admin) void goto('/kyce?settings=home', { replaceState: true });
	});

	let busy = $state(false),
		error = $state('');
	function fail(e: unknown) {
		error = apiErrorText(e, { detail: true });
	}
	let models = $state<Models | null>(null),
		nasStopped = $state(false);
	$effect(() => {
		if (!admin) return;
		api
			.get<{
				models?: Models;
				assist?: string;
				assistKey?: string;
				assistPath?: string;
				stopped?: boolean;
			}>('/kyce-app/settings')
			.then((v) => {
				models = v?.models ?? emptyModels();
				assist = v?.assist ?? '';
				assistKey = v?.assistKey ?? '';
				assistPath = v?.assistPath || '/agent-ollama';
				nasStopped = !!v?.stopped;
			}, fail);
		api
			.get<{ name: string }[]>('/users')
			.then((v) => (accounts = (v ?? []).map((a) => a.name).filter(Boolean)), fail);
	});
	async function setNasStopped(stopped: boolean) {
		busy = true;
		error = '';
		try {
			const v = await api.put<{ stopped?: boolean }>('/kyce-app/settings', { stopped });
			nasStopped = !!v?.stopped;
		} catch (e) {
			fail(e);
		} finally {
			busy = false;
		}
	}
	// Whose Kyce answers Home Assistant's questions ("" none).
	// Home Assistant sends the key as the API key of its Ollama integration;
	// the page shows it only on request.
	let assist = $state(''),
		assistKey = $state(''),
		assistPath = $state('/agent-ollama'),
		showKey = $state(false),
		renewing = $state(false),
		copied = $state(''),
		accounts = $state<string[]>([]);
	const assistAddresses = $derived([
		'http://' + location.hostname + assistPath,
		'https://' + location.host + assistPath,
	]);
	async function saveAssist(next: string, newKey = false) {
		busy = true;
		error = '';
		try {
			const body: { assist: string; newAssistKey?: boolean } = { assist: next };
			if (newKey) body.newAssistKey = true;
			const v = await api.put<{ assist?: string; assistKey?: string }>('/kyce-app/settings', body);
			assist = v?.assist ?? '';
			assistKey = v?.assistKey ?? '';
			renewing = false;
		} catch (e) {
			fail(e);
		} finally {
			busy = false;
		}
	}
	async function copy(what: string, text: string) {
		try {
			await navigator.clipboard.writeText(text);
		} catch {
			// Plain http in the home network: an invisible field does it.
			const area = document.createElement('textarea');
			area.value = text;
			area.style.position = 'fixed';
			area.style.opacity = '0';
			document.body.appendChild(area);
			area.select();
			document.execCommand('copy');
			area.remove();
		}
		copied = what;
		setTimeout(() => copied === what && (copied = ''), 1800);
	}
	async function saveModels(next: Models) {
		busy = true;
		error = '';
		try {
			models =
				(await api.put<{ models?: Models }>('/kyce-app/settings', { models: next }))?.models ??
				next;
		} catch (e) {
			fail(e);
		} finally {
			busy = false;
		}
	}
</script>

<PageHead title={t('kyceapp.title')}>
	<p class="muted">{t('kyceapp.intro')}</p>
</PageHead>
{#if error}<p class="notice-error pre" role="alert">{error}</p>{/if}

<SettingGroup id="kyce-mine-link">
	<SettingRow
		icon="sparkle"
		title={t('kyceapp.mineLink')}
		desc={t('kyceapp.mineLinkDesc')}
		href="/kyce?settings=home"
	/>
</SettingGroup>

{#if admin}
	<SettingGroup id="kyce-nas-stop" title={t('kyceapp.nasStop')} desc={t('kyceapp.nasStop.intro')}>
		<div class="stop" class:off={nasStopped}>
			<p class="state" role="status">
				<span class="mark" aria-hidden="true"></span>
				<strong>{nasStopped ? t('kyceapp.nasStop.stopped') : t('kyceapp.nasStop.on')}</strong>
			</p>
			<div>
				{#if nasStopped}
					<button
						type="button"
						class="btn btn-primary"
						disabled={busy}
						onclick={() => void setNasStopped(false)}>{t('kyceapp.nasStop.resume')}</button
					>
				{:else}
					<button
						type="button"
						class="btn btn-danger"
						disabled={busy}
						onclick={() => void setNasStopped(true)}>{t('kyceapp.nasStop.stop')}</button
					>
				{/if}
			</div>
		</div>
	</SettingGroup>
{/if}

{#if admin}
	<SettingGroup id="kyce-assist" title={t('kyceapp.assist')} desc={t('kyceapp.assist.intro')}>
		<SettingRow icon="home" title={t('kyceapp.assist.account')}>
			<select
				class="field"
				value={assist}
				disabled={busy}
				aria-label={t('kyceapp.assist.account')}
				onchange={(e) => void saveAssist(e.currentTarget.value)}
			>
				<option value="">{t('kyceapp.assist.none')}</option>
				{#each accounts as name (name)}<option value={name}>{name}</option>{/each}
			</select>
		</SettingRow>
		{#if assist}
			<SettingRow
				icon="link"
				title={t('kyceapp.assist.address')}
				desc={t('kyceapp.assist.addressHint')}
			>
				<span class="assist-values">
					{#each assistAddresses as address (address)}<span class="mono">{address}</span>{/each}
				</span>
			</SettingRow>
			<SettingRow icon="key" title={t('kyceapp.assist.key')} desc={t('kyceapp.assist.keyHint')}>
				<span class="assist-values">
					{#if showKey && assistKey}<span class="mono">{assistKey}</span>{/if}
					<span class="assist-buttons">
						<button
							class="btn"
							type="button"
							disabled={!assistKey}
							onclick={() => (showKey = !showKey)}
							>{showKey ? t('kyceapp.assist.hideKey') : t('kyceapp.assist.showKey')}</button
						>
						<button
							class="btn"
							type="button"
							disabled={!assistKey}
							onclick={() => void copy('key', assistKey)}
							>{copied === 'key' ? t('kyceapp.assist.copied') : t('kyceapp.assist.copyKey')}</button
						>
						<button class="btn" type="button" disabled={busy} onclick={() => (renewing = true)}
							>{t('kyceapp.assist.newKey')}</button
						>
					</span>
				</span>
			</SettingRow>
		{/if}
	</SettingGroup>
	{#if renewing}<Dialog
			title={t('kyceapp.assist.newKey')}
			locked={busy}
			onclose={() => (renewing = false)}
			><p>{t('kyceapp.assist.newKeyConfirm')}</p>
			<div class="dialog-actions">
				<button class="btn" disabled={busy} onclick={() => (renewing = false)}
					>{t('common.cancel')}</button
				><button
					class="btn btn-danger"
					disabled={busy}
					onclick={() => void saveAssist(assist, true)}>{t('kyceapp.assist.newKey')}</button
				>
			</div></Dialog
		>{/if}
{/if}

{#if admin && models}
	<SettingGroup id="kyce-models" title={t('kyceapp.models')} desc={t('kyceapp.models.intro')}>
		<KyceModels value={models} disabled={busy} onsave={(m) => void saveModels(m)} />
	</SettingGroup>
{/if}

<style>
	.pre {
		white-space: pre-wrap;
		overflow-wrap: anywhere;
	}
	.assist-values {
		display: flex;
		flex-direction: column;
		align-items: flex-end;
		gap: 0.4rem;
		min-width: 0;
	}
	.assist-values .mono {
		overflow-wrap: anywhere;
		text-align: right;
	}
	.assist-buttons {
		display: flex;
		flex-wrap: wrap;
		justify-content: flex-end;
		gap: 0.4rem;
	}
	.stop {
		display: flex;
		flex-direction: column;
		gap: var(--space-2);
		padding: var(--space-3);
		border: 1px solid var(--border);
		border-radius: var(--radius-tile);
		background: var(--surface);
	}
	.stop p {
		margin: 0;
	}
	.state {
		display: flex;
		align-items: center;
		gap: var(--space-2);
	}
	.mark {
		flex: none;
		width: 12px;
		height: 12px;
		border-radius: 50%;
		background: var(--status-ok);
	}
	.off .mark {
		border-radius: 2px;
		background: var(--status-error);
	}
</style>
