<script lang="ts">
	// 1.83 (AP G): Aufträge › Überwachung, for owners and administrators.
	// The rules of the monitoring with their state as text and symbol (never
	// colour alone), the last value and a small line of the last hour from
	// titand's RAM ring, templates to add (their numbers are suggestions),
	// pause, "Agent analysiert", "Test senden" (a push marked as a test)
	// and delete with a simple dialog.
	import Icon from '#lib/components/Icon.svelte';
	import Dialog from '#lib/components/Dialog.svelte';
	import type { IconName } from '#lib/components/Icon.svelte';
	import { apiErrorText, i18n, t, type MessageKey } from '#lib/i18n/index.svelte.ts';
	import {
		addMonitorRule,
		changeMonitorRule,
		deleteMonitorRule,
		monitorState,
		monitorTemplates,
		testMonitorRule,
		type Job,
		type MonitorRuleView,
		type MonitorSample,
		type MonitorStatus,
		type MonitorTemplate,
		type MonitorView,
	} from './api.ts';
	import { msg } from './labels.ts';

	let {
		jobs = [],
		poll = 60_000,
		firingCount = $bindable(0),
	}: {
		/** The jobs of the account: a change reloads the state. */
		jobs?: Job[];
		/** How often the state is read again (ms); 0: never. */
		poll?: number;
		/** 1.83 (AP M): the number of firing rules, for the badge of the section. */
		firingCount?: number;
	} = $props();

	let view = $state<MonitorView | null>(null),
		templates = $state<MonitorTemplate[]>([]),
		chosen = $state(''),
		error = $state(''),
		note = $state(''),
		busy = $state(''),
		removing = $state<MonitorRuleView | null>(null);

	async function load() {
		try {
			view = await monitorState(60);
			error = '';
		} catch (e) {
			error = apiErrorText(e);
		}
	}
	async function loadTemplates() {
		try {
			const list = await monitorTemplates();
			templates = Array.isArray(list) ? list : [];
		} catch {
			templates = [];
		}
	}
	$effect(() => {
		void jobs.map((j) => j.id + j.status).join();
		void load();
	});
	void loadTemplates();
	$effect(() => {
		if (poll <= 0) return;
		const timer = setInterval(() => void load(), poll);
		return () => clearInterval(timer);
	});

	const rules = $derived(view?.rules ?? []);
	const firing = $derived(rules.filter((r) => r.status === 'firing').length);
	$effect(() => {
		firingCount = firing;
	});

	const statusIcon: Record<MonitorStatus, IconName> = {
		ok: 'check',
		pending: 'clock',
		firing: 'warning',
		paused: 'pause',
		settle: 'clock',
		off: 'lock',
		unknown: 'info',
	};
	function templateTitle(tpl: MonitorTemplate) {
		return i18n.locale === 'en' ? tpl.titleEn : tpl.title;
	}
	function since(value?: string) {
		return value
			? new Date(value).toLocaleTimeString(undefined, { hour: '2-digit', minute: '2-digit' })
			: '';
	}
	function phaseText(phase: string, value?: string) {
		const text = msg('monitor.phase.' + phase);
		return value ? t('pa.monitor.since' as MessageKey, { state: text, time: since(value) }) : text;
	}
	function ruleText(r: MonitorRuleView['rule']) {
		const unit: Record<string, string> = {
			cpu: '%',
			ram: '%',
			swap: '%',
			disk_used: '%',
			disk_temp: '°C',
		};
		const what = msg('monitor.metric.' + r.metric) + (r.target ? ' · ' + r.target : '');
		let cond: string;
		if (r.op === 'in' || r.op === 'not_in')
			cond =
				msg('monitor.op.' + r.op) +
				' ' +
				(r.states ?? []).map((s) => msg('monitor.state.' + s)).join(', ');
		else if (r.op === 'rise')
			cond = t('pa.monitor.rise' as MessageKey, { n: r.threshold, days: r.days ?? 7 });
		else cond = r.op + ' ' + r.threshold + (unit[r.metric] ? ' ' + unit[r.metric] : '');
		const parts = [what + ' ' + cond];
		if (r.forMinutes) parts.push(t('pa.monitor.for' as MessageKey, { n: r.forMinutes }));
		parts.push(msg('monitor.severity.' + r.severity));
		return parts.join(' · ');
	}
	/** The points of the small line, in a 100 × 24 box. */
	function line(spark: MonitorSample[] = []) {
		if (spark.length < 2) return '';
		const values = spark.map((p) => p.value);
		const lo = Math.min(...values);
		const hi = Math.max(...values);
		const span = hi - lo || 1;
		const t0 = Date.parse(spark[0].at);
		const t1 = Date.parse(spark[spark.length - 1].at) - t0 || 1;
		return spark
			.map((p) => {
				const x = ((Date.parse(p.at) - t0) / t1) * 100;
				const y = 22 - ((p.value - lo) / span) * 20;
				return x.toFixed(1) + ',' + y.toFixed(1);
			})
			.join(' ');
	}
	function sparkLabel(spark: MonitorSample[] = []) {
		const values = spark.map((p) => p.value);
		return t('pa.monitor.spark' as MessageKey, {
			min: Math.min(...values),
			max: Math.max(...values),
			n: spark.length,
		});
	}

	async function run(id: string, fn: () => Promise<unknown>) {
		busy = id;
		error = '';
		note = '';
		try {
			await fn();
			await load();
		} catch (e) {
			error = apiErrorText(e);
		} finally {
			busy = '';
		}
	}
	const add = () =>
		run('add', async () => {
			if (!chosen) return;
			await addMonitorRule({ template: chosen });
			chosen = '';
		});
	const pause = (r: MonitorRuleView) =>
		run(r.rule.id, () =>
			changeMonitorRule(
				r.rule.id,
				r.status === 'paused' ? { paused: false, pauseHours: 0 } : { paused: true },
			),
		);
	const analyse = (r: MonitorRuleView) =>
		run(r.rule.id, () =>
			changeMonitorRule(r.rule.id, {
				action: r.rule.action === 'agent_run' ? 'notify' : 'agent_run',
			}),
		);
	const test = (r: MonitorRuleView) =>
		run(r.rule.id, async () => {
			const out = await testMonitorRule(r.rule.id);
			note = msg(out.off ? 'monitor.testOff' : out.sent ? 'monitor.testSent' : 'monitor.testNone');
		});
	const remove = () =>
		run(removing?.rule.id ?? '', async () => {
			if (!removing) return;
			await deleteMonitorRule(removing.rule.id);
			removing = null;
		});
</script>

<section class="pa-monitor" aria-labelledby="pa-monitor-title">
	<div class="pa-title-row">
		<h2 id="pa-monitor-title">
			{msg('monitor.title')}{#if firing}<span
					class="pa-monitor-count"
					aria-label={t('pa.monitor.firingN' as MessageKey, { n: firing })}>{firing}</span
				>{/if}
		</h2>
	</div>
	{#if error}<p class="pa-warning" role="alert"><Icon name="warning" />{error}</p>{/if}
	{#if note}<p class="pa-status" role="status"><Icon name="bell" />{note}</p>{/if}
	{#if view && !view.settled && rules.length}<p class="pa-status">
			<Icon name="clock" />{msg('monitor.settling')}
		</p>{/if}
	{#if !rules.length}<p class="pa-muted">{msg('monitor.none')}</p>{/if}
	<ul class="pa-monitor-list">
		{#each rules as r (r.rule.id)}
			<li class="pa-monitor-rule" data-status={r.status}>
				<div class="pa-monitor-head">
					<Icon name={statusIcon[r.status] ?? 'info'} />
					<span class="pa-monitor-name">
						<b>{r.rule.title}</b>
						<small>{ruleText(r.rule)}</small>
					</span>
					<span class="pa-monitor-state">{msg('monitor.status.' + r.status)}</span>
				</div>
				{#if r.targets.length}
					<ul class="pa-monitor-targets">
						{#each r.targets as tv (tv.target ?? '')}
							<li>
								<span class="pa-monitor-target">
									{#if tv.target}<b>{tv.target}</b>{/if}
									<span>{tv.known ? tv.text : msg('monitor.unknown')}</span>
									<small
										>{phaseText(tv.phase, tv.since)}{#if tv.flapping}{' · '}{msg(
												'monitor.flapping',
											)}{/if}{#if tv.held}{' · '}{msg(
												'monitor.held.' + tv.held,
											)}{/if}{#if tv.covered}{' · '}{msg(
												'monitor.covered.' + tv.covered,
											)}{/if}</small
									>
								</span>
								{#if line(tv.spark)}<svg
										class="pa-monitor-spark"
										viewBox="0 0 100 24"
										preserveAspectRatio="none"
										role="img"
										aria-label={sparkLabel(tv.spark)}><polyline points={line(tv.spark)} /></svg
									>{/if}
							</li>
						{/each}
					</ul>
				{/if}
				<div class="pa-monitor-actions">
					<button class="pa-button" disabled={busy === r.rule.id} onclick={() => pause(r)}
						><Icon name={r.status === 'paused' ? 'play' : 'pause'} />{msg(
							r.status === 'paused' ? 'monitor.resume' : 'monitor.pause',
						)}</button
					>
					<button
						class="pa-button"
						aria-pressed={r.rule.action === 'agent_run'}
						disabled={busy === r.rule.id}
						onclick={() => analyse(r)}
						>{#if r.rule.action === 'agent_run'}<Icon name="check" />{:else}<Icon
								name="sparkle"
							/>{/if}{msg('monitor.analyse')}</button
					>
					<button class="pa-button" disabled={busy === r.rule.id} onclick={() => test(r)}
						><Icon name="bell" />{msg('monitor.test')}</button
					>
					<button class="pa-button" disabled={busy === r.rule.id} onclick={() => (removing = r)}
						><Icon name="trash" />{msg('monitor.delete')}</button
					>
				</div>
			</li>
		{/each}
	</ul>
	{#if templates.length}
		<form
			class="pa-monitor-add"
			onsubmit={(e) => {
				e.preventDefault();
				void add();
			}}
		>
			<label
				>{msg('monitor.template')}<select class="field" bind:value={chosen}
					><option value="">{msg('monitor.choose')}</option>{#each templates as tpl (tpl.id)}<option
							value={tpl.id}>{templateTitle(tpl)}</option
						>{/each}</select
				></label
			>
			<button class="pa-primary" disabled={!chosen || busy === 'add'}
				><Icon name="plus" />{msg('monitor.add')}</button
			>
		</form>
		<p class="pa-muted">{msg('monitor.suggestion')}</p>
	{/if}
</section>

{#if removing}
	<Dialog
		title={msg('monitor.delete')}
		locked={busy === removing.rule.id}
		onclose={() => (removing = null)}
	>
		<p>{t('pa.monitor.deleteText' as MessageKey, { title: removing.rule.title })}</p>
		<div class="dialog-actions">
			<button type="button" class="btn" onclick={() => (removing = null)}>{msg('cancel')}</button>
			<button
				type="button"
				class="btn btn-danger"
				disabled={busy === removing.rule.id}
				onclick={remove}>{msg('monitor.delete')}</button
			>
		</div>
	</Dialog>
{/if}

<style>
	.pa-monitor {
		display: grid;
		gap: 8px;
		margin-bottom: 20px;
	}
	.pa-monitor h2 {
		margin: 0;
		font-size: 1.15em;
	}
	.pa-monitor > p {
		margin: 0;
	}
	.pa-monitor-count {
		display: inline-block;
		min-width: 1.4em;
		margin-inline-start: 0.4em;
		padding: 0 0.4em;
		border-radius: 999px;
		background: var(--pa-accent);
		color: var(--pa-on-accent, var(--pa-background));
		font-size: 0.75em;
		text-align: center;
		vertical-align: middle;
	}
	.pa-monitor-list,
	.pa-monitor-targets {
		list-style: none;
		margin: 0;
		padding: 0;
		display: grid;
		gap: 8px;
	}
	.pa-monitor-rule {
		display: grid;
		gap: 8px;
		padding: 10px 12px;
		border-radius: 14px;
		background: color-mix(in srgb, var(--pa-text) 7%, transparent);
		overflow-wrap: anywhere;
	}
	.pa-monitor-rule[data-status='firing'] {
		box-shadow: inset 3px 0 0 var(--pa-wait);
	}
	.pa-monitor-head {
		display: flex;
		flex-wrap: wrap;
		align-items: flex-start;
		gap: 10px;
	}
	.pa-monitor-name {
		flex: 1 1 14em;
		display: grid;
		gap: 2px;
	}
	.pa-monitor-name small,
	.pa-monitor-target small {
		color: var(--pa-muted);
	}
	.pa-monitor-state {
		font-weight: 600;
	}
	.pa-monitor-targets li {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 8px;
	}
	.pa-monitor-target {
		flex: 1 1 12em;
		display: flex;
		flex-wrap: wrap;
		gap: 4px 8px;
		align-items: baseline;
	}
	.pa-monitor-spark {
		width: 100px;
		height: 24px;
		flex: none;
	}
	.pa-monitor-spark polyline {
		fill: none;
		stroke: var(--pa-accent);
		stroke-width: 1.5;
		vector-effect: non-scaling-stroke;
	}
	.pa-monitor-actions {
		display: flex;
		flex-wrap: wrap;
		gap: 6px;
	}
	.pa-monitor-add {
		display: flex;
		flex-wrap: wrap;
		align-items: flex-end;
		gap: 8px;
	}
	.pa-monitor-add label {
		display: grid;
		gap: 4px;
		flex: 1 1 16em;
	}
</style>
