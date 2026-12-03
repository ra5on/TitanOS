<script lang="ts">
	// 1.78 (owner 03.12.2026: "Die ganzen Rechte kommen in den Agent … Admin
	// darf das NAS komplett steuern … die Benutzer nur ihre Daten … TitanOS
	// selber will ich in den Benutzereinstellungen haben"): what only an
	// administrator decides for an account – whether its Agent may work on
	// TitanOS itself and use an external provider (with or without tools).
	// Every other right the person sets in the Agent.
	import { api } from '#lib/api.ts';
	import Expander from '#lib/components/explorer/Expander.svelte';
	import { apiErrorText, t } from '#lib/i18n/index.svelte.ts';

	type Access = { nas: boolean; cloud: boolean; admin: boolean };
	let { name }: { name: string } = $props();
	let access = $state<Access | null>(null),
		tools = $state<string[] | null>(null),
		error = $state(''),
		busy = $state(false),
		open = $state(false);
	const path = $derived('/personal-agent/limits/' + encodeURIComponent(name));
	$effect(() => {
		const p = path;
		access = null;
		tools = null;
		error = '';
		// No answer (an older NAS, the owner seen by an administrator): no part.
		api
			.get<Access>(p)
			.then((v) => p === path && (access = v))
			.catch(() => {});
		api
			.get<{ accounts: string[] }>('/personal-agent/cloud-tools')
			.then((v) => (tools = Array.isArray(v?.accounts) ? v.accounts : []))
			.catch(() => (tools = null));
	});
	const summary = $derived(
		access
			? [
					t('pa.access.nas') + ': ' + t(access.nas ? 'pa.access.yes' : 'pa.access.no'),
					t('pa.access.cloud') + ': ' + t(access.cloud ? 'pa.access.yes' : 'pa.access.no'),
				].join(' · ')
			: '',
	);
	async function save(change: Partial<Pick<Access, 'nas' | 'cloud'>>) {
		busy = true;
		error = '';
		try {
			access = await api.put<Access>(path, change);
			// Without the cloud there are no tools for it either.
			if (change.cloud === false && tools?.includes(name)) await saveTools(false);
		} catch (e) {
			error = apiErrorText(e);
		} finally {
			busy = false;
		}
	}
	async function saveTools(on: boolean) {
		if (!tools) return;
		const next = on ? [...tools.filter((n) => n !== name), name] : tools.filter((n) => n !== name);
		const v = await api.put<{ accounts: string[] }>('/personal-agent/cloud-tools', {
			accounts: next,
		});
		tools = Array.isArray(v?.accounts) ? v.accounts : next;
	}
	async function toggleTools(on: boolean) {
		busy = true;
		error = '';
		try {
			await saveTools(on);
		} catch (e) {
			error = apiErrorText(e);
		} finally {
			busy = false;
		}
	}
</script>

{#if access}
	<Expander icon="sparkle" title={t('pa.access.title')} {summary} bind:open>
		<div class="access">
			<label class="line">
				<input
					type="checkbox"
					class="switch"
					role="switch"
					checked={access.nas}
					disabled={busy}
					onchange={(e) => void save({ nas: e.currentTarget.checked })}
				/>
				<span class="text"
					><span class="name">{t('pa.access.nas')}</span><span class="muted"
						>{t('pa.access.nasNote')}</span
					>{#if !access.admin}<span class="muted">{t('pa.access.userNote')}</span>{/if}</span
				>
			</label>
			<label class="line">
				<input
					type="checkbox"
					class="switch"
					role="switch"
					checked={access.cloud}
					disabled={busy}
					onchange={(e) => void save({ cloud: e.currentTarget.checked })}
				/>
				<span class="text"
					><span class="name">{t('pa.access.cloud')}</span><span class="muted"
						>{t('pa.access.cloudNote')}</span
					></span
				>
			</label>
			{#if tools}
				<label class="line">
					<input
						type="checkbox"
						class="switch"
						role="switch"
						checked={access.cloud && tools.includes(name)}
						disabled={busy || !access.cloud}
						onchange={(e) => void toggleTools(e.currentTarget.checked)}
					/>
					<span class="text"
						><span class="name">{t('pa.access.cloudTools')}</span><span class="muted"
							>{t('pa.access.cloudToolsNote')}</span
						></span
					>
				</label>
			{/if}
			<p class="muted hint">{t('pa.access.rightsHint')}</p>
			{#if error}<p class="notice-error" role="alert">{error}</p>{/if}
		</div>
	</Expander>
{/if}

<style>
	.access {
		display: grid;
		gap: var(--space-2);
		padding: var(--space-2-5) var(--space-4) var(--space-2-5)
			calc(var(--space-4) + 30px + var(--space-3));
	}
	.line {
		display: flex;
		align-items: flex-start;
		gap: var(--space-3);
		cursor: pointer;
	}
	.line .switch {
		flex: none;
		margin-top: 2px;
	}
	.text {
		display: grid;
		gap: 2px;
		min-width: 0;
	}
	.name {
		font-weight: 600;
	}
	.muted {
		font-size: var(--text-sm);
	}
	.hint {
		margin: var(--space-1) 0 0;
	}
	@media (max-width: 560px) {
		.access {
			padding-left: var(--space-4);
		}
	}
</style>
