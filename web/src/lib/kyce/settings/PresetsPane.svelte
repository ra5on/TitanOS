<script lang="ts">
	// 1.95: ready schedules (docs/KYCE.md "Überwachung, Vorausschau und
	// Rückblick") – watch mail of a sender, a reply, a folder or the NAS, the
	// daily outlook and the weekly review. Each makes an ordinary schedule
	// (POST /kyce/presets/{id}, optionally of a project); it is then managed
	// under Zeitpläne in the side column (/kyce?schedules=1).
	import { api } from '../../api.ts';
	import Icon from '../../components/Icon.svelte';
	import SettingGroup from '../../components/settings/SettingGroup.svelte';
	import { apiErrorText, t, tOr, type MessageKey } from '../../i18n/index.svelte.ts';
	import { areaLabel } from '../../kyce-app/kyce-app.ts';
	import { createPreset, loadPresets, whenText, type Preset } from '../../kyce-app/helpers.ts';
	import { kyceHref } from '../levels.ts';
	import type { Project } from '../types.ts';

	let presets = $state<Preset[] | null>(null),
		zone = $state(''),
		error = $state(''),
		busy = $state(''),
		made = $state<Record<string, string>>({}),
		rowError = $state<Record<string, string>>({}),
		when = $state<Record<string, string>>({}),
		params = $state<Record<string, Record<string, string>>>({}),
		project = $state<Record<string, string>>({}),
		projects = $state<Project[]>([]);

	$effect(() => {
		loadPresets().then(
			(v) => {
				presets = (v?.presets ?? []).filter((p) => !!p?.id);
				zone = v?.zone ?? '';
				for (const p of presets) {
					when[p.id] ??= p.when;
					params[p.id] ??= {};
				}
			},
			(e) => {
				presets ??= [];
				error = apiErrorText(e);
			},
		);
	});

	$effect(() => {
		api.get<{ projects?: Project[] }>('/kyce/projects').then(
			(v) => (projects = (v?.projects ?? []).filter((p) => !!p?.id)),
			() => (projects = []),
		);
	});

	const tr = (key: string, v?: Record<string, string>) => t(key as MessageKey, v);
	const kinds = ['watch', 'outlook', 'review'] as const;
	const missingRequired = (p: Preset) =>
		p.params.some((x) => x.required && !(params[p.id]?.[x.id] ?? '').trim());

	async function create(p: Preset) {
		busy = p.id;
		rowError = { ...rowError, [p.id]: '' };
		made = { ...made, [p.id]: '' };
		try {
			const filled = Object.fromEntries(
				Object.entries(params[p.id] ?? {})
					.map(([k, v]) => [k, v.trim()])
					.filter(([, v]) => v),
			);
			const x = await createPreset(p.id, {
				when: when[p.id],
				params: filled,
				...(project[p.id] ? { project: project[p.id] } : {}),
			});
			made = {
				...made,
				[p.id]: t('kyceapp.preset.made', { title: x.title, when: whenText(x.when, tr) }),
			};
			params[p.id] = {};
		} catch (e) {
			rowError = { ...rowError, [p.id]: apiErrorText(e) };
		} finally {
			busy = '';
		}
	}
</script>

<p class="intro muted">{t('kyceapp.preset.intro')}</p>
{#if error}<p class="notice-error" role="alert">{error}</p>{/if}
{#if presets === null}
	<p class="muted" role="status">{t('common.loading')}</p>
{:else}
	{#each kinds as kind (kind)}
		{@const group = presets.filter((p) => p.kind === kind)}
		{#if group.length}
			<SettingGroup
				id={'kyce-presets-' + kind}
				title={t(('kyceapp.preset.kind.' + kind) as 'kyceapp.preset.kind.watch')}
			>
				<ul class="list">
					{#each group as p (p.id)}
						<li class="preset" data-preset={p.id} class:off={!p.available}>
							<strong>{tOr('kyceapp.preset.' + p.id, p.id)}</strong>
							<p class="muted">{tOr('kyceapp.preset.' + p.id + 'Desc', '')}</p>
							{#if p.quiet}<p class="small">
									<Icon name="bell" size={14} />{t('kyceapp.preset.quiet')}
								</p>{/if}
							{#if !p.available}
								<p class="notice-warn small" role="note">
									{t('kyceapp.preset.missing', { area: areaLabel(p.missing ?? '') })}
								</p>
							{:else}
								<form
									class="form"
									onsubmit={(e) => {
										e.preventDefault();
										void create(p);
									}}
								>
									{#each p.params as x (x.id)}
										<label
											><span>{tOr('kyceapp.preset.param.' + x.id, x.id)}</span><input
												class="field"
												type="text"
												maxlength={x.max}
												required={x.required}
												bind:value={params[p.id][x.id]}
											/></label
										>
									{/each}
									<label
										><span>{t('kyceapp.preset.when')}</span><select
											class="field"
											bind:value={when[p.id]}
										>
											{#each p.whens as w (w)}<option value={w}>{whenText(w, tr)}</option>{/each}
										</select></label
									>
									{#if projects.length}
										<label
											><span>{t('kyce.schedules.project')}</span><select
												class="field"
												bind:value={project[p.id]}
											>
												<option value="">{t('kyce.schedules.noProject')}</option>
												{#each projects as pr (pr.id)}<option value={pr.id}
														>{pr.name || pr.id}</option
													>{/each}
											</select></label
										>
									{/if}
									<div class="actions">
										<button
											type="submit"
											class="btn btn-primary"
											disabled={busy === p.id || missingRequired(p)}
											><Icon name="plus" size={16} />{t('kyceapp.preset.create')}</button
										>
										{#if made[p.id]}<a class="btn" href={kyceHref({ view: 'schedules' })}
												><Icon name="clock" size={16} />{t('kyceapp.preset.toSchedules')}</a
											>{/if}
									</div>
									{#if made[p.id]}<p class="notice-info small" role="status">{made[p.id]}</p>{/if}
									{#if rowError[p.id]}<p class="notice-error small" role="alert">
											{rowError[p.id]}
										</p>{/if}
								</form>
							{/if}
						</li>
					{/each}
				</ul>
			</SettingGroup>
		{/if}
	{/each}
	<p class="muted small">{t('kyceapp.preset.limits')}</p>
	{#if zone}<p class="muted small">{t('kyceapp.preset.zone', { zone })}</p>{/if}
{/if}

<style>
	.intro {
		margin: 0;
		overflow-wrap: break-word;
	}
	.list {
		list-style: none;
		margin: 0;
		padding: 0;
	}
	.preset {
		display: flex;
		flex-direction: column;
		gap: var(--space-1-5);
		padding: var(--space-3) 0;
		border-bottom: 1px solid var(--border);
		min-width: 0;
	}
	.preset p {
		margin: 0;
		overflow-wrap: anywhere;
	}
	.small {
		font-size: 0.875rem;
		display: flex;
		align-items: center;
		gap: 0.35rem;
	}
	.form {
		display: flex;
		flex-direction: column;
		gap: var(--space-2);
		min-width: 0;
	}
	.form label {
		display: flex;
		flex-direction: column;
		gap: var(--space-1);
		min-width: 0;
	}
	.form .field {
		width: 100%;
		max-width: 28rem;
		box-sizing: border-box;
	}
	.actions {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-2);
	}
	.actions .btn {
		display: inline-flex;
		align-items: center;
		gap: var(--space-1-5);
	}
</style>
