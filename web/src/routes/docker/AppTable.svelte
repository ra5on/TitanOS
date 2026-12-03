<script lang="ts">
	// 1.46 (§127, iOS look): the apps as one grouped list of rows – a Compose
	// stack is one row that opens downward – with tile, name, image, state as
	// symbol and word, short figures, "Öffnen", Start/Stop and ⋯. In a wide
	// window the selected app's details stand beside the list (style W4).
	// The rows stack in a narrow window and on the phone (container queries:
	// the window's width, not the screen's); nothing scrolls sideways.
	import AppIcon from '#lib/components/AppIcon.svelte';
	import DetailPane from '#lib/components/explorer/DetailPane.svelte';
	import Icon from '#lib/components/Icon.svelte';
	import { formatBytes, formatPercent } from '#lib/format.ts';
	import { stackPrimary, type DockerGroup } from '#lib/docker-layout.ts';
	import { t } from '#lib/i18n/index.svelte.ts';
	import { imageParts } from '#lib/image-parts.ts';
	import { isRunning, portLabels, webLinks } from './container.ts';
	import type { DockerPage } from './docker-page.svelte.ts';

	let { p }: { p: DockerPage } = $props();
	const selected = $derived(p.selected);
	const PAGE_SIZE = 100;
	const MEMBER_SIZE = 40;
	let page = $state(0);
	let membersPage = $state<Record<string, number>>({});
	const last = $derived(Math.max(0, Math.ceil(p.shownGroups.length / PAGE_SIZE) - 1));
	const current = $derived(Math.min(page, last));
	const shown = $derived(p.shownGroups.slice(current * PAGE_SIZE, (current + 1) * PAGE_SIZE));
	$effect(() => {
		void p.search;
		void p.filter;
		page = 0;
	});
	function memberAt(id: string, count: number) {
		return Math.min(membersPage[id] ?? 0, Math.max(0, Math.ceil(count / MEMBER_SIZE) - 1));
	}

	/** The state of a row in one or a few words (capitalised like a label). */
	const stateWord = (group: DockerGroup) => {
		const state = p.stateOf.get(group.id) ?? 'stopped';
		return state === 'partial'
			? t('docker146.state.partial', {
					running: p.running(group).length,
					total: group.members.length,
				})
			: t(`docker146.state.${state}`);
	};
	/** The image the row names: the main service's, for a stack too. */
	const imageOf = (group: DockerGroup) =>
		(stackPrimary(group, p.layout.primaryServices) ?? group.members[0])?.image ?? '';
	const extras = (group: DockerGroup) =>
		[
			group.members.length > 1 ? t('docker.table.containers', { count: group.members.length }) : '',
			group.members.some((c) => c.hostNetwork) ? t('docker.table.hostNetwork') : '',
		].filter(Boolean);
</script>

{#snippet image(text: string, more: string[])}
	<!-- Breaks only after "/" or ":" (each part stays whole), never mid-word. -->
	<span class="image"
		>{#each imageParts(text) as part, i (i)}{#if i > 0}<wbr />{/if}<span class="image-part"
				>{part}</span
			>{/each}{#each more as extra (extra)}{' '}<span class="extra">·&nbsp;{extra}</span
			>{/each}</span
	>
{/snippet}

{#snippet figures(cpu: string, ram: string)}
	<!-- A figure and its unit stay together ("900 MB" never over two lines). -->
	<span class="figures"
		><span class="fig">{t('docker146.cpu', { value: cpu })}</span> ·
		<span class="fig">{t('docker146.ram', { value: ram })}</span></span
	>
{/snippet}

{#snippet stateMark(state: string, word: string, update: boolean)}
	<span class="state {state}"
		><span class="mark" aria-hidden="true"></span><span class="state-word">{word}</span></span
	>{#if update}<span class="update-word"
			><Icon name="warning" size={14} />{t('docker146.update')}</span
		>{/if}
{/snippet}

{#snippet pager(at: number, final: number, go: (to: number) => void)}
	<div class="pager" aria-label={t('docker146.pager.title')} role="group">
		<button type="button" class="btn" disabled={at === 0} onclick={() => go(at - 1)}
			>{t('docker146.pager.prev')}</button
		>
		<span role="status">{t('docker146.pager.position', { page: at + 1, total: final + 1 })}</span>
		<button type="button" class="btn" disabled={at === final} onclick={() => go(at + 1)}
			>{t('docker146.pager.next')}</button
		>
	</div>
{/snippet}

<div class="explorer" class:with-pane={!!selected && p.wide}>
	<section class="apps" aria-label={t('docker146.list')}>
		<!-- .table-wrap/.app-table: the names the width check of 1.41 looks for. -->
		<div class="table-wrap app-table">
			{#if last > 0}{@render pager(current, last, (to) => (page = to))}{/if}
			<ul class="app-rows">
				{#each shown as group (group.id)}
					{@const state = p.stateOf.get(group.id) ?? 'stopped'}
					{@const on = p.isOn(group) || state === 'restarting'}
					{@const app = p.groupApp(group)}
					{@const icon = group.members.find((c) => c.icon)?.icon ?? ''}
					{@const cpu = p.groupCpu(group)}
					{@const ports = p.groupPorts(group)}
					{@const busy = p.groupBusy(group)}
					{@const primary = stackPrimary(group, p.layout.primaryServices)}
					{@const links =
						primary?.state === 'running' ? webLinks(primary, p.host, p.tailscaleHost) : []}
					<!-- 1.80 (owner 03.12.2026: "da hätte ich lieber die IP mit dem
					     passenden Port"): "Öffnen" goes to the NAS's address
					     with the app's port; the HTTPS name (app.<name>.local), which not
					     every device resolves, stays in the menu. -->
					{@const link =
						links.find((item) => item.icon === 'globe') ??
						links.find((item) => item.icon === 'lock') ??
						links.find((item) => item.icon === 'external') ??
						links[0]}
					<!-- svelte-ignore a11y_no_noninteractive_tabindex, a11y_no_noninteractive_element_interactions -->
					<li
						class="app-row"
						class:clickable={!!app || (p.wide && !p.phone)}
						class:selected={selected?.id === group.id}
						aria-current={selected?.id === group.id ? 'true' : undefined}
						tabindex={p.wide && !p.phone ? 0 : undefined}
						data-app={group.name}
						onclick={(event) => p.rowClick(event, group)}
						ondblclick={(event) => p.rowOpen(event, group)}
						onkeydown={(event) => p.rowKey(event, group)}
						oncontextmenu={(event) => {
							event.preventDefault();
							p.rowMenu = { group, x: event.clientX, y: event.clientY };
						}}
					>
						<span class="tile" class:own={!!icon} style:--hue={p.hue(group.name)} aria-hidden="true"
							>{#if icon}<AppIcon src={icon} name={group.name} />{:else}<Icon
									name="box"
									size={18}
									fill
								/>{/if}</span
						>
						<span class="main">
							<span class="title-line"
								>{#if p.phone}<a
										class="name-link"
										href="/docker?group={encodeURIComponent(group.id)}">{group.name}</a
									>{:else if app}<a class="name-link" href="/docker/apps/{encodeURIComponent(app)}"
										>{group.name}</a
									>{:else}<strong class="name-link">{group.name}</strong
									>{/if}{#if group.members.length > 1}<button
										type="button"
										class="twisty"
										class:open={p.expanded.has(group.id)}
										aria-expanded={p.expanded.has(group.id)}
										aria-label={t('docker.table.showContainers', { name: group.name })}
										title={t('docker.table.showContainers', { name: group.name })}
										onclick={() => p.toggleMembers(group)}
										><Icon name="chevronRight" size={13} /></button
									>{/if}</span
							>
							{@render image(imageOf(group), extras(group))}
						</span>
						<span class="meta">
							<span class="state-cell"
								>{@render stateMark(state, stateWord(group), p.groupUpdate(group))}</span
							>
							<span class="figure-cell"
								>{#if on}{@render figures(
										formatPercent(cpu),
										formatBytes(p.groupRam(group)),
									)}{/if}{#if ports.length}<span class="ports"
										>{t('docker146.ports', { ports: ports.join(', ') })}</span
									>{/if}</span
							>
						</span>
						<span class="acts">
							{#if link}
								<a class="btn pill" href={link.href} target="_blank" rel="noreferrer"
									>{t('docker.table.open')}</a
								>
							{/if}
							<button
								type="button"
								class={on ? 'btn round' : 'btn pill'}
								class:beside-open={on && !!link}
								disabled={busy || p.globalBusy}
								aria-label={t(on ? 'docker.table.stopNamed' : 'docker.table.startNamed', {
									name: group.name,
								})}
								title={t(on ? 'docker.stop' : 'docker.start')}
								onclick={() => p.groupAction(group, on ? 'stop' : 'start')}
								>{#if on}<Icon name="stop" size={14} />{:else}{t('docker.start')}{/if}</button
							>
							<button
								type="button"
								class="btn round"
								aria-label={t('docker.actionsFor', { name: group.name })}
								title={t('docker.actionsFor', { name: group.name })}
								aria-haspopup="menu"
								aria-expanded={p.rowMenu?.group.id === group.id}
								onpointerdown={() =>
									(p.rowMenuWasOpen = p.rowMenu?.group.id === group.id ? group.id : '')}
								onclick={(event) => p.openRowMenu(group, event.currentTarget)}
								><Icon name="more" size={16} /></button
							>
						</span>
					</li>
					{#if group.members.length > 1 && p.expanded.has(group.id)}
						{@const at = memberAt(group.id, group.members.length)}
						{#if group.members.length > MEMBER_SIZE}
							<li class="member-pager">
								{@render pager(
									at,
									Math.ceil(group.members.length / MEMBER_SIZE) - 1,
									(to) => (membersPage[group.id] = to),
								)}
							</li>
						{/if}
						{#each group.members.slice(at * MEMBER_SIZE, (at + 1) * MEMBER_SIZE) as c (c.id)}
							{@const cOn = isRunning(c)}
							{@const cState = p.memberState(c)}
							<li class="app-row member" data-container={c.name}>
								<span class="tile member-gap" aria-hidden="true"></span>
								<span class="main">
									<span class="title-line"
										><strong class="name-link">{c.service || c.name}</strong></span
									>
									{@render image(c.image, [])}
								</span>
								<span class="meta">
									<span class="state-cell"
										>{@render stateMark(
											cState,
											t(`docker146.state.${cState}`),
											c.updateAvailable,
										)}</span
									>
									<span class="figure-cell"
										>{#if cOn}{@render figures(
												formatPercent(c.cpuPercent),
												formatBytes(c.memoryBytes),
											)}{/if}{#if portLabels(c).length}<span class="ports"
												>{t('docker146.ports', { ports: portLabels(c).join(', ') })}</span
											>{/if}</span
									>
								</span>
								<span class="acts"></span>
							</li>
						{/each}
					{/if}
				{/each}
			</ul>
		</div>
	</section>
	{#if selected}
		{@const sApp = p.groupApp(selected)}
		{@const sOn = p.isOn(selected)}
		{@const sIcon = selected.members.find((c) => c.icon)?.icon ?? ''}
		<div class="detail-area" class:overlay={!p.wide}>
			<DetailPane
				title={selected.name}
				sub={stateWord(selected)}
				facts={[
					[t('docker.detail.containers'), String(selected.members.length)],
					[t('docker.cpu'), sOn ? formatPercent(p.groupCpu(selected)) : ''],
					[t('docker.ram'), sOn ? formatBytes(p.groupRam(selected)) : ''],
					[t('docker.column.ports'), p.groupPorts(selected).join(', ')],
					[t('docker.detail.image'), [...new Set(selected.members.map((c) => c.image))].join(', ')],
					[t('docker.update'), p.groupUpdate(selected) ? t('docker.detail.updateReady') : ''],
				]}
				onclose={() => (p.selectedId = null)}
			>
				{#snippet icon()}<span
						class="tile big-tile"
						class:own={!!sIcon}
						style:--hue={p.hue(selected.name)}
						aria-hidden="true"
						>{#if sIcon}<AppIcon src={sIcon} name={selected.name} />{:else}<Icon
								name="box"
								size={28}
								fill
							/>{/if}</span
					>{/snippet}
				{#snippet actions()}
					{#if sApp}<a class="btn btn-primary" href="/docker/apps/{encodeURIComponent(sApp)}"
							>{t('docker.edit')}</a
						>{/if}
					<button
						type="button"
						class="btn"
						disabled={p.groupBusy(selected) || p.globalBusy}
						onclick={() => p.groupAction(selected, sOn ? 'stop' : 'start')}
						>{t(sOn ? 'docker.stop' : 'docker.start')}</button
					>
					<button
						type="button"
						class="btn icon-btn"
						aria-label={t('docker.actionsFor', { name: selected.name })}
						title={t('docker.actionsFor', { name: selected.name })}
						aria-haspopup="menu"
						onclick={(event) => p.openRowMenu(selected, event.currentTarget)}
						><Icon name="more" size={15} /></button
					>
				{/snippet}
			</DetailPane>
		</div>
	{/if}
</div>

<style>
	.pager {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: var(--space-2);
		padding: var(--space-2);
		color: var(--muted);
	}
	.member-pager {
		list-style: none;
		padding-inline-start: var(--space-4);
	}

	.explorer {
		display: grid;
		grid-template-columns: minmax(0, 1fr);
		align-items: start;
		gap: var(--space-4);
	}
	.explorer.with-pane {
		grid-template-columns: minmax(0, 1fr) 300px;
	}
	.apps {
		container: docker-list / inline-size;
		min-width: 0;
	}
	.detail-area {
		min-width: 0;
	}
	.detail-area.overlay {
		position: fixed;
		z-index: 8;
		inset-block: 12px;
		inset-inline-end: 12px;
		inline-size: min(21rem, calc(100% - 24px));
		overflow: auto;
		padding: 2px;
		background: var(--surface);
		border: 1px solid var(--border);
		border-radius: var(--radius-tile);
		box-shadow: 0 6px 28px #0003;
	}
	.icon-btn {
		width: var(--control-height);
		padding: 0;
	}
	/* One rounded block, rows with inset separators (like SettingGroup). */
	.app-rows {
		margin: 0;
		padding: 0;
		list-style: none;
		background: var(--ios-row, var(--panel-bg));
		border-radius: var(--ios-radius, var(--radius-tile));
		overflow: clip;
	}
	.app-row {
		position: relative;
		display: grid;
		/* Every row is a grid of its own: the buttons get the same room in
		   each, so state and figures line up from row to row. */
		grid-template-columns: 30px minmax(0, 1fr) minmax(8.5rem, 10rem) minmax(9rem, 12rem) minmax(
				10rem,
				auto
			);
		grid-template-areas: 'tile main state figs acts';
		align-items: center;
		gap: var(--space-1) var(--space-3);
		min-height: 62px;
		padding: var(--space-2-5) var(--space-4);
		transition: background 0.12s ease;
	}
	.app-row + .app-row::before {
		content: '';
		position: absolute;
		top: 0;
		right: 0;
		left: calc(var(--space-4) + 30px + var(--space-3));
		border-top: 1px solid var(--ios-sep, var(--border));
		pointer-events: none;
	}
	.app-row.clickable {
		cursor: pointer;
	}
	.app-row:hover {
		background: color-mix(in srgb, var(--text) 4%, transparent);
	}
	.app-row.selected,
	.app-row.selected:hover {
		background: color-mix(in srgb, var(--accent) 16%, transparent);
	}
	.app-row:focus-visible {
		outline: 2px solid color-mix(in srgb, var(--text) 55%, transparent);
		outline-offset: -2px;
	}
	.app-row.member {
		min-height: 52px;
		background: color-mix(in srgb, var(--bg) 22%, transparent);
	}
	/* The symbol on a coloured tile; an app's own icon on no tile at all. */
	.tile {
		grid-area: tile;
		align-self: start;
		display: grid;
		place-items: center;
		width: 30px;
		height: 30px;
		overflow: hidden;
		border-radius: 8.5px;
		color: #fff;
		background-color: hsl(var(--hue) 55% 42%);
		background-image: linear-gradient(
			180deg,
			rgb(255 255 255 / 0.28),
			rgb(255 255 255 / 0) 60%,
			rgb(0 0 0 / 0.12)
		);
		box-shadow:
			inset 0 1px 0 rgb(255 255 255 / 0.3),
			0 1px 2px rgb(0 0 0 / 0.25);
		font-size: var(--text-sm);
		font-weight: 700;
	}
	.tile.own,
	.tile.member-gap {
		background: none;
		box-shadow: none;
		color: var(--text);
	}
	.big-tile {
		width: 52px;
		height: 52px;
		border-radius: 14px;
	}
	.main {
		grid-area: main;
		display: flex;
		flex-direction: column;
		gap: 2px;
		min-width: 0;
	}
	.title-line {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 2px var(--space-1-5);
		min-width: 0;
	}
	.name-link {
		color: var(--text);
		font-weight: 600;
		text-decoration: none;
		overflow-wrap: anywhere;
	}
	a.name-link:hover,
	a.name-link:focus-visible {
		text-decoration: underline;
	}
	.member .name-link {
		font-weight: 500;
	}
	.twisty {
		display: grid;
		place-items: center;
		width: 24px;
		height: 24px;
		padding: 0;
		border: 0;
		border-radius: 999px;
		background: var(--ios-fill, var(--chip));
		color: var(--muted);
		cursor: pointer;
		transition: transform 0.15s;
	}
	.twisty.open {
		transform: rotate(90deg);
	}
	.twisty:hover {
		color: var(--text);
	}
	.image {
		color: var(--muted);
		font-size: var(--text-sm);
		line-height: 1.4;
	}
	/* A part breaks inside only when it alone is longer than the line. */
	.image-part {
		display: inline-block;
		max-width: 100%;
		overflow-wrap: anywhere;
	}
	.fig {
		white-space: nowrap;
	}
	.extra {
		white-space: nowrap;
	}
	/* Wide rows: state and figures in columns of their own. */
	.meta {
		display: contents;
	}
	.state-cell {
		grid-area: state;
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 2px var(--space-2-5);
		min-width: 0;
	}
	.figure-cell {
		grid-area: figs;
		display: flex;
		flex-direction: column;
		gap: 1px;
		min-width: 0;
		color: var(--muted);
		font-size: var(--text-sm);
		font-variant-numeric: tabular-nums;
	}
	.figures,
	.ports {
		overflow-wrap: break-word;
	}
	.state,
	.update-word {
		display: inline-flex;
		align-items: center;
		gap: 7px;
		font-size: var(--text-base);
		white-space: nowrap;
	}
	.update-word {
		gap: 5px;
		color: var(--warn-text);
	}
	/* The mark has a shape of its own per state (dot, ring, triangle). */
	.state .mark {
		flex: none;
		width: 8px;
		height: 8px;
		border-radius: 50%;
		background: currentColor;
	}
	.state.stopped .mark {
		background: none;
		border: 1.5px solid currentColor;
	}
	.state.restarting .mark,
	.state.error .mark {
		width: 10px;
		height: 9px;
		border-radius: 0;
		clip-path: polygon(50% 0, 100% 100%, 0 100%);
	}
	.state.running {
		color: var(--ok-text);
	}
	.state.partial,
	.state.restarting {
		color: var(--warn-text);
	}
	.state.error {
		color: var(--error-text);
	}
	.state.stopped {
		color: var(--muted);
	}
	.acts {
		grid-area: acts;
		display: flex;
		align-items: center;
		justify-content: flex-end;
		gap: var(--space-2);
	}
	.acts .btn {
		flex: none;
		white-space: nowrap;
	}
	.pill {
		min-height: 32px;
		height: 32px;
		padding: 0 15px;
	}
	.round {
		width: 32px;
		min-width: 32px;
		height: 32px;
		min-height: 32px;
		padding: 0;
		border-radius: 999px;
	}
	@media (prefers-reduced-motion: reduce) {
		.app-row,
		.twisty {
			transition: none;
		}
	}
	/* A narrow window: state and figures under the image, the buttons at the right. */
	@container docker-list (max-width: 46rem) {
		.app-row {
			grid-template-columns: 30px minmax(0, 1fr) auto;
			grid-template-areas:
				'tile main acts'
				'tile meta acts';
			align-items: start;
		}
		.meta {
			grid-area: meta;
			display: flex;
			flex-wrap: wrap;
			align-items: center;
			gap: 2px var(--space-3);
			min-width: 0;
		}
		.state-cell,
		.figure-cell {
			grid-area: auto;
		}
		.figure-cell {
			flex-direction: row;
			flex-wrap: wrap;
			gap: 2px var(--space-3);
		}
		.state,
		.update-word {
			font-size: var(--text-sm);
		}
	}
	/* The phone: state and figures over the row's width under the image;
	   beside "Öffnen" only ⋯ (Stop is in its menu), as in the draft. */
	@container docker-list (max-width: 30rem) {
		.app-row {
			grid-template-areas:
				'tile main acts'
				'tile meta meta';
		}
		.acts .beside-open {
			display: none;
		}
		.meta {
			flex-direction: column;
			align-items: flex-start;
		}
		.app-row {
			padding-inline: var(--space-3) var(--space-3);
		}
		.app-row + .app-row::before {
			left: calc(var(--space-3) + 30px + var(--space-3));
		}
	}
	/* Very narrow: the buttons under the text instead of beside it. */
	@container docker-list (max-width: 20rem) {
		.app-row {
			grid-template-columns: 30px minmax(0, 1fr);
			grid-template-areas: 'tile main' 'tile meta' 'tile acts';
		}
		.acts {
			justify-content: flex-start;
			flex-wrap: wrap;
		}
	}
	/* 1.81 (mobile review): by touch every button and the app's name take at least 44 × 44 px. */
	@media (pointer: coarse) {
		.pill,
		.round {
			min-height: 44px;
			height: 44px;
		}
		.round {
			width: 44px;
			min-width: 44px;
		}
		a.name-link {
			display: inline-flex;
			align-items: center;
			min-height: 44px;
			min-width: 44px;
		}
		/* The small round arrow keeps its picture; the area around it takes the touch. */
		.twisty {
			position: relative;
		}
		.twisty::after {
			content: '';
			position: absolute;
			inset: -10px;
		}
	}
</style>
