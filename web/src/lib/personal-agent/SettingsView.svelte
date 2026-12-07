<script lang="ts" module>
	// 1.51+ (owner 29.11.2026, phone: "Wenn ich … eine rechte verändere dann
	// springt der zurück zu den Einstellungen"): saving a right replaces the
	// Agent's state; the groups closed again and the page jumped to the top.
	// Which groups are open and how far the page is scrolled live here, so a
	// save (or the view being built anew) keeps both.
	const opened = $state<Record<string, boolean>>({});
	let scrolled = 0;
	let scrolledAt = 0;
</script>

<script lang="ts">
	import { onMount, tick } from 'svelte';
	import Icon from '#lib/components/Icon.svelte';
	import { apiErrorText, t } from '#lib/i18n/index.svelte.ts';
	import { levels, type Settings, type State, type Job, type Source, type Level } from './api.ts';
	import { reason, msg, capTitle, appTitle, preferredLevel } from './labels.ts';
	import Appearance from './Appearance.svelte';
	import Skills from './Skills.svelte';
	import AndroidApps from '../../routes/account/AndroidApps.svelte';
	import { i18n } from '#lib/i18n/index.svelte.ts';
	import MemoryList from './MemoryList.svelte';
	import ReadingRights from './ReadingRights.svelte';
	import UnattendedSettings from './UnattendedSettings.svelte';
	import LimitsSettings from './LimitsSettings.svelte';
	import NoticeSettings from './NoticeSettings.svelte';
	import { isRead } from './reading.ts';
	import ModelSettings from './ModelSettings.svelte';
	import SharesSettings from './SharesSettings.svelte';
	import AnswerSettings from './AnswerSettings.svelte';
	import type { LocalModel } from './model.ts';
	let {
		snapshot,
		settingsFocus,
		model,
		localAllowed,
		onmodelchange,
		sources,
		onjob,
		ondraft,
		onsave,
		pending,
	}: {
		snapshot: State;
		settingsFocus: '' | 'permissions' | 'model' | 'storage';
		model: LocalModel;
		localAllowed: boolean;
		onmodelchange: () => void;
		sources: Source[];
		onjob: (job: Job) => void;
		ondraft: (s: Partial<Settings> | null) => void;
		onsave: (s: Partial<Settings>) => Promise<void>;
		pending: boolean;
	} = $props();
	let error = $state('');
	let section = $state<HTMLElement>();
	// A link to a group (model, permissions) opens it; the others stay as left.
	$effect.pre(() => {
		if (settingsFocus) opened[settingsFocus] = true;
	});
	onMount(() => {
		const el = section;
		// Built anew right after a save: back to where the person was. Opened
		// later from the menu, the settings start at the top as before.
		if (el && !settingsFocus && scrolled && Date.now() - scrolledAt < 4000) el.scrollTop = scrolled;
		const keep = () => {
			scrolled = el?.scrollTop ?? 0;
			scrolledAt = Date.now();
		};
		el?.addEventListener('scroll', keep, { passive: true });
		const onchange = () => (scrolledAt = Date.now());
		el?.addEventListener('change', onchange);
		if (settingsFocus)
			void tick().then(() =>
				section
					?.querySelector<HTMLElement>('[data-section="' + settingsFocus + '"] summary')
					?.focus(),
			);
		return () => {
			el?.removeEventListener('scroll', keep);
			el?.removeEventListener('change', onchange);
		};
	});
	// 1.45: reading has its own group at the top (ReadingRights).
	const others = $derived(snapshot.capabilities.filter((c) => !isRead(c)));
	const groups = $derived([...new Set(others.map((c) => c.app))]);
	async function choose(id: string, v: Level) {
		try {
			await onsave({ rights: { ...snapshot.settings.rights, [id]: v } });
		} catch {
			/* shown on page */
		}
	}
</script>

<div class="pa-pane" bind:this={section}>
	<h1>Kyce · {msg('settings')}</h1>
	{#if !['agent.invalid', 'kyce-nas.invalid'].includes(location.hostname)}
		<details class="pa-settings-card">
			<summary
				>{i18n.locale === 'de'
					? 'Verbindungen · Handy koppeln'
					: 'Connections · Pair phone'}</summary
			><AndroidApps />
		</details>
	{/if}
	<div class="pa-settings-card">
		<Appearance settings={snapshot.settings} {ondraft} {onsave} {pending} />
	</div>
	<details class="pa-settings-card" data-section="permissions" bind:open={opened.permissions}>
		<summary><Icon name="shield" />{msg('permissions')}</summary>
		<p class="pa-muted">{msg('rightsNote')}</p>
		<ReadingRights
			caps={snapshot.capabilities}
			rights={snapshot.settings.rights ?? {}}
			{pending}
			onrights={(rights) => void onsave({ rights }).catch(() => {})}
		/>
		{#each groups as group}<h3>{appTitle(group)}</h3>
			<div class="pa-rights">
				{#each others.filter((c) => c.app === group) as c (c.id)}
					<div class="pa-right-row">
						<span
							><b>{capTitle(c)}</b><small
								>{msg('effective')} · {msg(c.effective)}{reason(c) ? ' · ' + reason(c) : ''}</small
							></span
						>
						<select
							aria-label={capTitle(c)}
							value={snapshot.settings.rights?.[c.id] ?? preferredLevel(c)}
							disabled={pending}
							onchange={(e) => choose(c.id, e.currentTarget.value as Level)}
						>
							{#each levels as v}<option
									value={v}
									disabled={levels.indexOf(v) > levels.indexOf(c.ceiling)}>{msg(v)}</option
								>{/each}</select
						>
					</div>{/each}
			</div>{/each}
		<!-- 1.83 (AP E-a): runs without the person, per risk class. -->
		<UnattendedSettings
			settings={snapshot.settings}
			caps={snapshot.capabilities}
			{pending}
			{onsave}
		/>
		<!-- 1.83 (AP K.3): every limit per day with today's use. -->
		{#if opened.permissions}<LimitsSettings settings={snapshot.settings} {pending} {onsave} />{/if}
	</details>
	<details class="pa-settings-card" data-section="model" bind:open={opened.model}>
		<summary><Icon name="chip" />{msg('model')}</summary><ModelSettings
			{model}
			{localAllowed}
			{onmodelchange}
		/>
	</details>
	<!-- 1.91: what Kyce may do in each share, and the folder of new documents. -->
	<details class="pa-settings-card" data-section="storage" bind:open={opened.storage}>
		<summary><Icon name="folder" />{t('papim.shares.title')}</summary>
		{#if opened.storage}<SharesSettings />{/if}
	</details>
	<!-- 1.54 (PLAN §142/§143): sources, what the Agent knows, Abläufe. -->
	<details class="pa-settings-card" data-section="answers" bind:open={opened.answers}>
		<summary><Icon name="sparkle" />{msg('answers')}</summary>
		<AnswerSettings settings={snapshot.settings} {pending} {onsave} />
	</details>
	<details class="pa-settings-card" bind:open={opened.notices}>
		<summary><Icon name="bell" />{msg('notices')}</summary>
		<!-- 1.83 (AP J): switches, quiet hours, delivery state, devices. -->
		{#if opened.notices}<NoticeSettings settings={snapshot.settings} {pending} {onsave} />{/if}
	</details>
	<details class="pa-settings-card" data-section="memory" bind:open={opened.memory}>
		<summary><Icon name="book" />{msg('memory')}</summary>{#if opened.memory}<MemoryList />{/if}
	</details>
	<details class="pa-settings-card" bind:open={opened.extra}>
		<summary><Icon name="grid" />{msg('skills')}</summary><Skills
			caps={snapshot.capabilities}
			{sources}
			{onjob}
		/>
	</details>
	<div class="pa-settings-card">
		<div class="pa-title-row">
			<h3>{msg('backgroundJobs')}</h3>
			<button
				class="pa-icon"
				aria-label={msg(snapshot.settings.paused ? 'continueAll' : 'pauseAll')}
				disabled={pending || !!snapshot.settings.kill}
				onclick={() => void onsave({ paused: !snapshot.settings.paused }).catch(() => {})}
				><Icon name={snapshot.settings.paused ? 'play' : 'pause'} /></button
			>
		</div>
		<small>{msg(snapshot.settings.paused ? 'paused' : 'ready')}</small>
	</div>
	{#if error}<p class="pa-warning" role="alert">{error}</p>{/if}
</div>
