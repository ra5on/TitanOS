<script lang="ts">
	// What the person's own Nod may do over MCP (1.98; rows since 2.02).
	// 2.03 (owner 11.12.2026: "Wir haben bei Nod 2 mal Einstellung für
	// Berechtigung, einmal reicht"): one set per account, set under
	// Benutzer › Konto › Nod. Owners and administrators get a row "Rechte
	// bearbeiten" to their own account there; an ordinary user sees the same
	// cards without switches and that the administrator sets them.
	import { api } from '../api.ts';
	import SettingGroup from '../components/settings/SettingGroup.svelte';
	import SettingRow from '../components/settings/SettingRow.svelte';
	import { apiErrorText, t } from '../i18n/index.svelte.ts';
	import { session } from '../session.svelte.ts';
	import NodRightsList from './NodRightsList.svelte';
	import { nodAreas, type NodArea } from './nod.ts';

	let areas = $state<NodArea[] | null>(null),
		has = $state(false),
		error = $state('');
	const me = $derived(session.data?.user?.name ?? '');
	const admin = $derived(['owner', 'admin'].includes(session.data?.user?.role ?? ''));

	$effect(() => {
		api.get<{ areas?: NodArea[]; nod?: boolean }>('/nod/rights').then(
			(v) => {
				areas = nodAreas(v);
				has = v?.nod === true;
			},
			(e) => {
				areas = [];
				error = apiErrorText(e);
			},
		);
	});
</script>

{#if error}<p class="notice-error" role="alert">{error}</p>{/if}
{#if areas === null}
	<p class="muted" role="status">{t('common.loading')}</p>
{:else if admin}
	{#if !has}<p class="muted" data-nod-none>{t('nod203.mine.noneAdmin')}</p>{/if}
	<div data-nod-mine="admin">
		<SettingGroup id="nod-mine" title={t('nod198.mine.title')} desc={t('nod203.mine.admin')}>
			<SettingRow
				id="nod-mine-edit"
				icon="shield"
				title={t('nod203.mine.edit')}
				desc={t('nod203.mine.editDesc')}
				href={'/users?account=' + encodeURIComponent(me) + '&nod=rights'}
			/>
		</SettingGroup>
	</div>
{:else}
	{#if !has}<p class="muted" data-nod-none>{t('nod198.mine.none')}</p>{/if}
	<div data-nod-mine="view">
		<NodRightsList
			{areas}
			mode="view"
			group={'nod-mine'}
			title={t('nod198.mine.title')}
			desc={t('nod203.mine.view')}
		/>
	</div>
{/if}
