<script lang="ts">
	// 1.83 (AP K.1): Aufträge › Protokoll – the account-wide audit log of
	// the Agent: every decision about a tool with filters (task, tool,
	// decision, time span), the export as JSON and the check of the hash
	// chain (state as text and symbol, never colour alone). Read only when
	// the section is opened.
	import Icon from '#lib/components/Icon.svelte';
	import type { IconName } from '#lib/components/Icon.svelte';
	import { apiErrorText, t, type MessageKey } from '#lib/i18n/index.svelte.ts';
	import {
		AUDIT_DECISIONS,
		AUDIT_EVENTS,
		auditExport,
		auditLog,
		auditVerify,
		listTasks,
		type AuditEntry,
		type AuditFilter,
		type AuditPage,
		type AuditVerify,
		type Task,
	} from './api.ts';
	import { msg } from './labels.ts';

	let { open = $bindable(false) }: { open?: boolean } = $props();

	let page = $state<AuditPage | null>(null),
		tasks = $state<Task[]>([]),
		filter = $state<AuditFilter>({}),
		verify = $state<AuditVerify | null>(null),
		error = $state(''),
		busy = $state(false);

	const a = (key: string, values?: Record<string, string | number>) =>
		t(('pa.audit.' + key) as MessageKey, values);
	const icons: Record<string, IconName> = {
		auto: 'check',
		queued: 'lock',
		approved: 'unlock',
		rejected: 'close',
		expired: 'clock',
		blocked: 'stop',
		error: 'warning',
		injection_suspected: 'shield',
		kill: 'power',
		resume: 'play',
		limit: 'filter',
		lost: 'warning',
	};
	const kindOf = (e: AuditEntry) => e.event ?? e.decision ?? 'auto';
	const taskTitle = (id?: string) => (id ? (tasks.find((t) => t.id === id)?.title ?? '') : '');

	async function load() {
		busy = true;
		try {
			page = await auditLog(filter);
			error = '';
		} catch (e) {
			error = apiErrorText(e);
		} finally {
			busy = false;
		}
	}
	let loaded = false;
	$effect(() => {
		if (open && !loaded) {
			loaded = true;
			void load();
			void listTasks()
				.then((list) => (tasks = Array.isArray(list) ? list : []))
				.catch(() => {});
		}
	});
	function set(key: keyof AuditFilter, value: string) {
		filter = { ...filter, [key]: value || undefined };
		void load();
	}
	async function check() {
		busy = true;
		try {
			verify = await auditVerify();
			error = '';
		} catch (e) {
			error = apiErrorText(e);
		} finally {
			busy = false;
		}
	}
	async function save() {
		try {
			await auditExport(filter);
		} catch (e) {
			error = apiErrorText(e);
		}
	}
	const verifyText = $derived.by(() => {
		const v = verify;
		if (!v) return '';
		const file = v.file ? a('file.' + v.file) : '';
		switch (v.status) {
			case 'ok':
				return a('v.ok', { lines: v.lines, archived: v.archived });
			case 'empty':
				return a('v.empty');
			case 'warning':
				return a('v.warning.' + (v.problem ?? 'unconfirmed_tail'));
			default:
				return a('v.broken.' + (v.problem ?? 'unreadable'), { line: v.line ?? 0, file });
		}
	});
	const verifyIcon = $derived<IconName>(
		verify?.status === 'ok' || verify?.status === 'empty' ? 'check' : 'warning',
	);
</script>

<details class="pa-audit" bind:open>
	<summary><Icon name="list" /><span>{a('title')}</span></summary>
	<p class="pa-muted">{a('note')}</p>
	<div class="pa-audit-filters">
		<label class="pa-field"
			>{a('decision')}<select
				value={filter.decision ?? ''}
				onchange={(e) => set('decision', e.currentTarget.value)}
				><option value="">{a('all')}</option
				>{#each [...AUDIT_DECISIONS, ...AUDIT_EVENTS] as d (d)}<option value={d}
						>{a('d.' + d)}</option
					>{/each}</select
			></label
		>
		<label class="pa-field"
			>{a('tool')}<select
				value={filter.tool ?? ''}
				onchange={(e) => set('tool', e.currentTarget.value)}
				><option value="">{a('all')}</option>{#each page?.tools ?? [] as tool (tool)}<option
						value={tool}>{tool}</option
					>{/each}</select
			></label
		>
		<label class="pa-field"
			>{a('task')}<select
				value={filter.task ?? ''}
				onchange={(e) => set('task', e.currentTarget.value)}
				><option value="">{a('all')}</option>{#each tasks as task (task.id)}<option value={task.id}
						>{task.title}</option
					>{/each}</select
			></label
		>
		<label class="pa-field"
			>{a('from')}<input
				class="field"
				type="date"
				value={filter.from ?? ''}
				onchange={(e) => set('from', e.currentTarget.value)}
			/></label
		>
		<label class="pa-field"
			>{a('to')}<input
				class="field"
				type="date"
				value={filter.to ?? ''}
				onchange={(e) => set('to', e.currentTarget.value)}
			/></label
		>
	</div>
	<div class="pa-audit-actions">
		<button type="button" class="pa-button" disabled={busy} onclick={() => void check()}
			><Icon name="shield" />{a('verify')}</button
		>
		<button type="button" class="pa-button" disabled={busy} onclick={() => void save()}
			><Icon name="download" />{a('export')}</button
		>
		<button
			type="button"
			class="pa-icon"
			disabled={busy}
			aria-label={a('reload')}
			title={a('reload')}
			onclick={() => void load()}><Icon name="refresh" /></button
		>
	</div>
	{#if verify}<p
			class="pa-status pa-audit-verify"
			class:broken={verify.status === 'broken'}
			role="status"
		>
			<Icon name={verifyIcon} size={16} /><span
				>{verifyText}{#if verify.residue}<small>{a('v.residue')}</small>{/if}</span
			>
		</p>{/if}
	{#if error}<p class="pa-warning" role="alert">{error}</p>{/if}
	{#if page && !page.entries.length}<p class="pa-muted">{a('none')}</p>{/if}
	{#if page?.entries.length}
		<ul class="pa-audit-list">
			{#each page.entries as e (e.hash)}<li>
					<p class="pa-audit-head">
						<Icon name={icons[kindOf(e)] ?? 'info'} size={16} /><b>{a('d.' + kindOf(e))}</b
						>{#if e.tool}<code>{e.tool}</code>{/if}
					</p>
					{#if e.summary}<p class="pa-audit-summary">{e.summary}</p>{/if}
					<!-- The separators as strings: whitespace at the start of a block is dropped. -->
					<small
						>{[
							new Date(e.t).toLocaleString(),
							e.trigger ? a('trigger.' + e.trigger) : '',
							taskTitle(e.task) ?? '',
							e.foreign?.length
								? a('foreign', { kinds: e.foreign.map((k) => a('kind.' + k)).join(', ') })
								: '',
						]
							.filter(Boolean)
							.join(' · ')}</small
					>
				</li>{/each}
		</ul>
		{#if page.truncated}<p class="pa-muted">
				{a('more', { shown: page.entries.length, total: page.total })}
			</p>{/if}
	{/if}
</details>

<style>
	.pa-audit {
		display: grid;
		gap: 10px;
		margin: 16px 0;
	}
	.pa-audit > summary {
		display: flex;
		align-items: center;
		gap: 8px;
		font-weight: 600;
		cursor: pointer;
	}
	.pa-audit > p {
		margin: 0;
		overflow-wrap: anywhere;
	}
	.pa-audit-filters,
	.pa-audit-actions {
		display: flex;
		flex-wrap: wrap;
		gap: 8px 12px;
		align-items: flex-end;
	}
	.pa-audit-filters .pa-field {
		flex: 1 1 10em;
		min-width: 0;
	}
	.pa-audit-filters select,
	.pa-audit-filters input {
		max-width: 100%;
	}
	.pa-audit-verify {
		display: flex;
		align-items: flex-start;
		gap: 8px;
	}
	.pa-audit-verify span {
		display: grid;
		gap: 2px;
		overflow-wrap: anywhere;
	}
	.pa-audit-verify.broken {
		font-weight: 600;
	}
	.pa-audit-list {
		list-style: none;
		margin: 0;
		padding: 0;
		display: grid;
		gap: 6px;
	}
	.pa-audit-list li {
		display: grid;
		gap: 4px;
		padding: 8px 12px;
		border-radius: 12px;
		background: color-mix(in srgb, var(--pa-text) 6%, transparent);
	}
	.pa-audit-head {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 6px;
		margin: 0;
	}
	.pa-audit-head code {
		overflow-wrap: anywhere;
	}
	.pa-audit-summary {
		margin: 0;
		overflow-wrap: anywhere;
		white-space: normal;
	}
	.pa-audit-list small {
		overflow-wrap: anywhere;
	}
</style>
