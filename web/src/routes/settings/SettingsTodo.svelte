<script lang="ts">
	// "Zu erledigen" (§121, kept in 1.47): the states of the settings (update,
	// battery, certificate, overdue backup; read once by the settings layout),
	// failed backups and the open steps of the setup list of /welcome.
	// `compact` (the NAS column of a window): a row "Nichts zu erledigen" when
	// all is done. On the phone the group only appears with something in it.
	import { onMount } from 'svelte';
	import type { IconName } from '#lib/components/Icon.svelte';
	import SettingGroup from '#lib/components/settings/SettingGroup.svelte';
	import SettingRow from '#lib/components/settings/SettingRow.svelte';
	import { t, type MessageKey } from '#lib/i18n/index.svelte.ts';
	import { noticeLink } from '#lib/notice-link.ts';
	import { settingsAreas } from '#lib/settings-search.ts';
	import { settingsStates } from '#lib/settings-states.svelte.ts';
	import { checkSetup, type SetupTodo, type SetupTodoKey } from '#lib/setup-checklist.ts';

	let {
		admin,
		compact = false,
		prefix = 'todo',
	}: { admin: boolean; compact?: boolean; prefix?: string } = $props();

	const areaLabel = (id: string) => {
		const area = settingsAreas.find((a) => a.id === id);
		return area ? t(area.label) : id;
	};
	const setupIcons: Record<SetupTodoKey, IconName> = {
		'welcome.todoVolume': 'disk',
		'welcome.todoShare': 'folder',
		'welcome.todoTwoFactor': 'key',
		'welcome.todoNotify': 'bell',
		'welcome.todoStick': 'gear',
		'welcome.todoApps': 'box',
		'welcome.todoHardware': 'chip',
		'welcome.todoDrivers': 'tool',
		'welcome.todoBackup': 'archive',
		'welcome.todoRemote': 'globe',
		'welcome.todoPush': 'phone',
	};
	const states = $derived(Object.entries(settingsStates()));
	let setup = $state<SetupTodo[] | null>(null);
	let setupFailed = $state(false);
	let failedBackups = $state<string[]>([]);
	const open = $derived((setup ?? []).filter((todo) => todo.done === false));
	const any = $derived(
		states.length > 0 || open.length > 0 || failedBackups.length > 0 || setupFailed,
	);

	onMount(() => {
		void checkSetup(admin).then((result) => {
			setup = result.todos;
			setupFailed = result.failed;
			failedBackups = result.failedBackups;
		});
	});
</script>

{#if any || compact}
	<SettingGroup title={t('settingshome.todo')} id={prefix}>
		{#each failedBackups as job (job)}
			<SettingRow
				href={noticeLink('backup_failed', job) ?? undefined}
				icon="archive"
				title={job}
				desc={t('error.backup_failed')}
			>
				{#snippet control()}<span class="chip error">{t('backup.failed')}</span>{/snippet}
			</SettingRow>
		{/each}
		{#each states as [area, state] (area)}
			<SettingRow
				href="/settings/{area}"
				icon={settingsAreas.find((a) => a.id === area)?.icon ?? 'bell'}
				title={areaLabel(area)}
			>
				{#snippet control()}<span class="chip {state.tone}">{t(state.text)}</span>{/snippet}
			</SettingRow>
		{/each}
		{#each open as todo (todo.key)}
			<SettingRow
				href={todo.href}
				icon={setupIcons[todo.key]}
				title={t(todo.key)}
				desc={t(`${todo.key}Text` as MessageKey)}
			/>
		{/each}
		{#if setup === null}
			<p class="note" role="status">{t('settingshome.todo.checking')}</p>
		{:else if !any}
			<div role="status"><SettingRow icon="check" title={t('settingshome.todo.none')} /></div>
		{/if}
		{#if setupFailed}<p class="note">{t('settingshome.todo.unknown')}</p>{/if}
	</SettingGroup>
{/if}

<style>
	.note {
		margin: 0;
		font-size: var(--text-base);
		color: var(--muted);
	}
	.chip {
		white-space: normal;
	}
</style>
