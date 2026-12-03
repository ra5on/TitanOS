<script lang="ts">
	// 1.77 (PLAN §149/§150): which accounts may answer with an external
	// provider (OpenAI, Claude) and the Agent's tools. Off for everyone by
	// default; the account then switches it on with its own key. Owners and
	// administrators only (the page and the server check).
	import { onMount } from 'svelte';
	import SettingGroup from '#lib/components/settings/SettingGroup.svelte';
	import SettingRow from '#lib/components/settings/SettingRow.svelte';
	import { api, type User } from '#lib/api.ts';
	import { apiErrorText } from '#lib/i18n/index.svelte.ts';
	import { msg } from './labels.ts';
	let { users }: { users: User[] } = $props();
	let allowed = $state<string[] | null>(null),
		error = $state(''),
		busy = $state(false);
	onMount(() => {
		api
			.get<{ accounts: string[] }>('/personal-agent/cloud-tools')
			.then((v) => (allowed = Array.isArray(v?.accounts) ? v.accounts : []))
			.catch((e) => (error = apiErrorText(e)));
	});
	async function toggle(name: string, on: boolean) {
		if (!allowed) return;
		busy = true;
		error = '';
		const next = on ? [...allowed, name] : allowed.filter((n) => n !== name);
		try {
			const v = await api.put<{ accounts: string[] }>('/personal-agent/cloud-tools', {
				accounts: next,
			});
			allowed = Array.isArray(v?.accounts) ? v.accounts : next;
		} catch (e) {
			error = apiErrorText(e);
		} finally {
			busy = false;
		}
	}
</script>

<SettingGroup id="cloud-tools" title={msg('cloudTools.title')} desc={msg('cloudTools.note')}>
	{#if allowed}
		{#each users as u (u.name)}
			<SettingRow icon="globe" title={u.name} for={'pa-cloud-' + u.name}>
				{#snippet control()}<input
						id={'pa-cloud-' + u.name}
						type="checkbox"
						class="switch"
						role="switch"
						disabled={busy}
						checked={allowed?.includes(u.name) ?? false}
						onchange={(e) => void toggle(u.name, e.currentTarget.checked)}
					/>{/snippet}
			</SettingRow>
		{/each}
	{/if}
	{#if error}<p class="notice-error" role="alert">{error}</p>{/if}
</SettingGroup>
