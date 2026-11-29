<script lang="ts">
	import { onMount } from 'svelte';
	import SettingGroup from '#lib/components/settings/SettingGroup.svelte';
	import PageHead from '#lib/components/PageHead.svelte';
	import Icon from '#lib/components/Icon.svelte';
	import { api, type User } from '#lib/api.ts';
	import { apiErrorText, t } from '#lib/i18n/index.svelte.ts';
	import { session } from '#lib/session.svelte.ts';
	import {
		agentState,
		levels,
		capabilityLimits,
		saveLimits,
		webSettings,
		saveWebSettings,
		type Level,
		type Capability,
	} from './api.ts';
	import { msg, capTitle, appTitle } from './labels.ts';
	import './personal.css';
	let users = $state<User[]>([]),
		caps = $state<Capability[]>([]),
		account = $state(''),
		rights = $state<Record<string, Level>>({}),
		defaults = $state<Record<string, Level>>({});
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
	let busy = $state(false),
		error = $state(''),
		dirty = $state(false),
		saved = $state(false),
		ready = $state(false);
	async function select(name: string) {
		account = name;
		ready = false;
		dirty = false;
		saved = false;
		error = '';
		rights = {};
		if (!name) return;
		try {
			const data = await capabilityLimits(name);
			if (account === name) {
				rights = data.rights ?? {};
				defaults = data.defaults ?? {};
				ready = true;
			}
		} catch (e) {
			if (account === name) error = apiErrorText(e);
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
		void Promise.all([api.get<User[]>('/users'), agentState()])
			.then(async ([list, state]) => {
				users = list.filter((u) => u.role !== 'owner' || session.data?.user?.role === 'owner');
				caps = state.capabilities;
				await select(users[0]?.name ?? '');
			})
			.catch((e) => (error = apiErrorText(e)));
	});
	function choose(id: string, level: string) {
		const next = { ...rights };
		if (!level) delete next[id];
		else next[id] = level as Level;
		rights = next;
		dirty = true;
		saved = false;
	}
	async function save() {
		if (!account || !ready || busy) return;
		busy = true;
		error = '';
		try {
			await saveLimits(account, rights);
			dirty = false;
			saved = true;
		} catch (e) {
			error = apiErrorText(e);
		} finally {
			busy = false;
		}
	}
</script>

<PageHead title={msg('admin')} />
<section class="pa-ui pa-admin">
	<SettingGroup id="users" title={t('pa.userLimits')} desc={msg('limitsNote')}>
		<label class="pa-field"
			>{msg('account')}<select
				value={account}
				disabled={busy || dirty}
				onchange={(e) => void select(e.currentTarget.value)}
				>{#each users as u (u.name)}<option value={u.name}>{u.name}</option>{/each}</select
			></label
		>
	</SettingGroup>
	<SettingGroup id="web" title={t('pa.webSearch')} desc={msg('webSearchNote')}>
		<label class="pa-field"
			>{msg('searx')}<input
				type="url"
				inputmode="url"
				autocomplete="off"
				placeholder="http://192.168.1.10:8580"
				bind:value={searx}
				disabled={!searxReady || searxBusy}
				oninput={() => (searxSaved = false)}
			/></label
		>
		<div class="pa-actions">
			<button class="pa-primary" disabled={!searxReady || searxBusy} onclick={saveSearx}
				>{msg('save')}</button
			>{#if searxSaved}<small role="status"><Icon name="check" size={14} />{msg('saved')}</small
				>{/if}
		</div>
		{#if searxError}<p role="alert" class="pa-warning"><Icon name="info" />{searxError}</p>{/if}
	</SettingGroup>
	<SettingGroup id="speedtest" title={t('pa.speedtest.title')} desc={t('pa.speedtest.note')}>
		<label class="pa-field"
			>{t('pa.speedtest.address')}<input
				type="url"
				inputmode="url"
				autocomplete="off"
				placeholder="http://192.168.1.20:8080"
				bind:value={speed}
				disabled={!searxReady || speedBusy}
				oninput={() => (speedSaved = false)}
			/></label
		>
		<div class="pa-filterbar" role="group" aria-label={t('pa.speedtest.default')}>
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
		</div>
		<div class="pa-actions">
			<button class="pa-primary" disabled={!searxReady || speedBusy} onclick={saveSpeed}
				>{msg('save')}</button
			>{#if speedSaved}<small role="status"><Icon name="check" size={14} />{msg('saved')}</small
				>{/if}
		</div>
		{#if speedError}<p role="alert" class="pa-warning"><Icon name="info" />{speedError}</p>{/if}
	</SettingGroup>
	{#if error}<p role="alert" class="pa-warning"><Icon name="info" />{error}</p>{/if}
	{#if ready}{#each [...new Set(caps.map((c) => c.app))] as group}<div class="pa-settings-card">
				<h2>{appTitle(group)}</h2>
				<div class="pa-rights">
					{#each caps.filter((c) => c.app === group) as c (c.id)}
						<label
							><span
								><b>{capTitle(c)}</b>{#if c.sensitive}<small
										><Icon name="lock" size={14} />{msg('sensitive')}</small
									>{/if}</span
							>
							<select
								aria-label={capTitle(c)}
								value={rights[c.id] ?? ''}
								onchange={(e) => choose(c.id, e.currentTarget.value)}
								><option value="">{msg('default')} · {msg(defaults[c.id] ?? 'never')}</option
								>{#each levels as level}<option value={level}>{msg(level)}</option>{/each}</select
							></label
						>
					{/each}
				</div>
			</div>{/each}<button class="pa-primary" disabled={!dirty || busy} onclick={save}
			>{msg('save')}</button
		>{#if dirty}<button class="pa-button" disabled={busy} onclick={() => select(account)}
				>{msg('cancel')}</button
			>{/if}{#if saved}<small role="status">{msg('saved')}</small>{/if}{/if}
</section>
