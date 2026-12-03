<script lang="ts">
	import { onMount } from 'svelte';
	import SettingGroup from '#lib/components/settings/SettingGroup.svelte';
	import SettingRow from '#lib/components/settings/SettingRow.svelte';
	import PageHead from '#lib/components/PageHead.svelte';
	import Icon from '#lib/components/Icon.svelte';
	import { apiErrorText, t } from '#lib/i18n/index.svelte.ts';
	import { webSettings, saveWebSettings } from './api.ts';
	import { msg } from './labels.ts';
	import ModelTuning from './ModelTuning.svelte';
	import './personal.css';
	// 1.78 (owner 03.12.2026): the rights of an account are no longer set
	// here – the person sets them in the Agent, and what an administrator
	// decides (TitanOS, external AI) is in the account management
	// (AgentAccess.svelte). This page keeps the model and the internet.
	// 1.45: the person's own SearXNG for the Agent's web search; empty
	// searches with DuckDuckGo.
	let searx = $state(''),
		searxReady = $state(false),
		searxBusy = $state(false),
		searxSaved = $state(false),
		searxError = $state('');
	async function saveSearx() {
		searxBusy = true;
		searxError = '';
		searxSaved = false;
		try {
			searx = (await saveWebSettings({ searx: searx.trim() })).searx;
			searxSaved = true;
		} catch (e) {
			searxError = apiErrorText(e);
		} finally {
			searxBusy = false;
		}
	}
	// 1.50 (§137 "Beides wählbar"): the own LibreSpeed server of the speed
	// test and which server a test uses when the request names none.
	let speed = $state(''),
		speedDefault = $state<'cloudflare' | 'own'>('cloudflare'),
		speedBusy = $state(false),
		speedSaved = $state(false),
		speedError = $state('');
	async function saveSpeed() {
		speedBusy = true;
		speedError = '';
		speedSaved = false;
		try {
			const v = await saveWebSettings({
				speedtest: speed.trim(),
				speedtestDefault: speed.trim() ? speedDefault : 'cloudflare',
			});
			speed = v.speedtest ?? '';
			speedDefault = v.speedtestDefault === 'own' ? 'own' : 'cloudflare';
			speedSaved = true;
		} catch (e) {
			speedError = apiErrorText(e);
		} finally {
			speedBusy = false;
		}
	}
	onMount(() => {
		void webSettings()
			.then((v) => {
				searx = v.searx ?? '';
				speed = v.speedtest ?? '';
				speedDefault = v.speedtestDefault === 'own' ? 'own' : 'cloudflare';
				searxReady = true;
			})
			.catch((e) => (searxError = apiErrorText(e)));
	});
</script>

<PageHead title={msg('admin')} />
<!-- 1.51 (§138-4, owner 29.11.2026 "alles einheitlich … wie auf der
     Startansicht"): the parts of this page are groups of rows like every
     other page of the settings – field or choice at the right of its row,
     the save button below the rows of its group. -->
<section class="pa-ui pa-admin">
	<ModelTuning />
	<SettingGroup id="web" title={t('pa.webSearch')} desc={msg('webSearchNote')}>
		<SettingRow icon="search" title={msg('searx')} for="pa-admin-searx">
			{#snippet control()}<input
					id="pa-admin-searx"
					class="field"
					type="url"
					inputmode="url"
					autocomplete="off"
					placeholder="http://192.168.1.10:8580"
					bind:value={searx}
					disabled={!searxReady || searxBusy}
					oninput={() => (searxSaved = false)}
				/>{/snippet}
		</SettingRow>
		<div class="row-actions">
			<button class="btn btn-primary" disabled={!searxReady || searxBusy} onclick={saveSearx}
				>{msg('save')}</button
			>{#if searxSaved}<span class="chip ok" role="status"
					><Icon name="check" size={14} />{msg('saved')}</span
				>{/if}
		</div>
		{#if searxError}<p role="alert" class="notice-error">{searxError}</p>{/if}
	</SettingGroup>
	<SettingGroup id="speedtest" title={t('pa.speedtest.title')} desc={t('pa.speedtest.note')}>
		<SettingRow icon="globe" title={t('pa.speedtest.address')} for="pa-admin-speed">
			{#snippet control()}<input
					id="pa-admin-speed"
					class="field"
					type="url"
					inputmode="url"
					autocomplete="off"
					placeholder="http://192.168.1.20:8080"
					bind:value={speed}
					disabled={!searxReady || speedBusy}
					oninput={() => (speedSaved = false)}
				/>{/snippet}
		</SettingRow>
		<SettingRow icon="activity" title={t('pa.speedtest.default')}>
			{#snippet control()}<div
					class="pa-filterbar"
					role="group"
					aria-label={t('pa.speedtest.default')}
				>
					{#each ['cloudflare', 'own'] as const as choice (choice)}<button
							type="button"
							aria-pressed={speedDefault === choice}
							disabled={!searxReady || speedBusy || (choice === 'own' && !speed.trim())}
							onclick={() => {
								speedDefault = choice;
								speedSaved = false;
							}}
							>{#if speedDefault === choice}<Icon name="check" size={14} />{/if}{t(
								choice === 'own' ? 'pa.speedtest.own' : 'pa.speedtest.cloudflare',
							)}</button
						>{/each}
				</div>{/snippet}
		</SettingRow>
		<div class="row-actions">
			<button class="btn btn-primary" disabled={!searxReady || speedBusy} onclick={saveSpeed}
				>{msg('save')}</button
			>{#if speedSaved}<span class="chip ok" role="status"
					><Icon name="check" size={14} />{msg('saved')}</span
				>{/if}
		</div>
		{#if speedError}<p role="alert" class="notice-error">{speedError}</p>{/if}
	</SettingGroup>
</section>
