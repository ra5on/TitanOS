<script lang="ts">
	// What the person's own Nod may do over MCP (1.98; rows since 2.02, owner
	// 10.12.2026): per area and kind of action Nie, Nachfragen or Automatisch,
	// below the ceiling the administrator set (GET/PUT /nod/rights).
	// "Nachfragen" makes Nod wait for a confirmation in TitanOS
	// (ApprovalCards), for reading too.
	import { api } from '../api.ts';
	import SettingGroup from '../components/settings/SettingGroup.svelte';
	import { apiErrorText, t } from '../i18n/index.svelte.ts';
	import NodRightsList from './NodRightsList.svelte';
	import { nodAreas, type Choice, type NodArea } from './nod.ts';

	let areas = $state<NodArea[] | null>(null),
		has = $state(false),
		error = $state(''),
		busy = $state(false);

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

	async function save(choices: Record<string, Choice>) {
		busy = true;
		error = '';
		try {
			const v = await api.put<{ areas?: NodArea[]; nod?: boolean }>('/nod/rights', { choices });
			areas = nodAreas(v);
		} catch (e) {
			error = apiErrorText(e);
		} finally {
			busy = false;
		}
	}
</script>

{#if error}<p class="notice-error" role="alert">{error}</p>{/if}
{#if areas === null}
	<p class="muted" role="status">{t('common.loading')}</p>
{:else}
	{#if !has}<p class="muted" data-nod-none>{t('nod198.mine.none')}</p>{/if}
	<SettingGroup id="nod-mine" title={t('nod198.mine.title')} desc={t('nod202.mine.hint')}>
		<div class="srow-block wide" data-nod-mine>
			<NodRightsList {areas} mode="mine" {busy} onchange={(v) => void save(v)} />
		</div>
	</SettingGroup>
{/if}
