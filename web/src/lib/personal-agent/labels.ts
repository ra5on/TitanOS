import { t, tOr, type MessageKey } from '../i18n/index.svelte.ts';
import type { Capability, Job, Level, Source } from './api.ts';
import { jobOutput, sendPreview, stepTool } from './sources.ts';
import type { IconName } from '../components/Icon.svelte';

export const msg = (key: string) => t(('pa.' + key) as MessageKey);
export function sourceTitle(s: Source): string {
	return s.label || s.id;
}
export function iconFor(kind: string): IconName {
	const group = kind.split('.')[0].split('-')[0];
	switch (group) {
		case 'mail':
			return 'mail';
		case 'calendar':
		case 'event':
			return 'calendar';
		case 'task':
		case 'reminders':
			return 'check';
		case 'contact':
		case 'contacts':
			return 'person';
		case 'file':
		case 'files':
		case 'office':
		case 'attachment':
		case 'office':
		case 'document':
			return 'fileText';
		case 'folder':
			return 'folder';
		case 'backup':
			return 'disk';
		case 'chat':
			return 'chat';
		case 'speech':
			return 'mic';
		case 'web':
			return 'globe';
		case 'docs':
		case 'help':
			return 'book';
		case 'nas':
			return 'drives';
		case 'home':
			return 'home';
		case 'notes':
		case 'note':
			return 'note';
		default:
			return 'sparkle';
	}
}
/** A capability's name in the language of the page; the server's German title otherwise. */
export function capTitle(cap: Pick<Capability, 'id' | 'title'>): string {
	return tOr('pa.cap.' + cap.id, cap.title);
}
/** The heading of a group of capabilities. */
export function appTitle(app: string): string {
	return tOr('pa.app.' + app, app);
}
/** The level of a capability while the account chose none. */
export function preferredLevel(cap: Pick<Capability, 'id' | 'preferred'>): Level {
	return cap.preferred ?? (cap.id === 'agent.example' || cap.id === 'chat.ask' ? 'auto' : 'ask');
}
export function reason(cap: Capability): string {
	return cap.reason
		? {
				admin: msg('ceiling') + ' · ' + msg('never'),
				personal: msg('permissions') + ' · ' + msg('never'),
				admin_ask: msg('ceiling') + ' · ' + msg('ask'),
				personal_ask: msg('permissions') + ' · ' + msg('ask'),
				approval_required: msg('sensitive'),
				app: msg('appUnavailable'),
			}[cap.reason] || cap.reason
		: '';
}
export function jobTitle(job: Job, caps: Capability[]): string {
	const cap = caps.find((c) => c.id === stepTool(job));
	return jobOutput(job)?.title || (cap ? capTitle(cap) : stepTool(job));
}
export function outputKind(job: Job): string {
	const data = jobOutput(job)?.data;
	if (data && typeof data === 'object' && 'draft' in data) return msg('draft');
	if (job.status !== 'done') return msg('preview');
	if (
		sendPreview(job) &&
		data &&
		typeof data === 'object' &&
		'accepted' in data &&
		data.accepted === true
	)
		return msg('verified');
	return msg('result');
}

export function failure(job: Job): string {
	switch (job.error) {
		case 'effect_unconfirmed':
			return msg('uncertain');
		case 'effect_rejected':
			return msg(sendPreview(job) ? 'mailRejected' : 'actionRejected');
		case 'action_already_attempted':
			return msg('duplicate');
		case 'permission_revoked':
			return msg('revoked');
		case 'tool_failed':
			return msg('failedTool');
		case 'model_offline':
			return msg('failedModelOffline');
		case 'model_missing':
			return msg('failedModelMissing');
		case 'model_tools_unavailable':
			return msg('failedModelTools');
		case 'model_unattended_unconfirmed':
			return msg('failedModelUnconfirmed');
		case 'unattended_off':
			return msg('run.error.unattended_off');
		case 'task_time_passed':
			return msg('failedTimePassed');
		case 'model_timeout':
			return msg('failedModelTimeout');
		case 'model_empty':
			return msg('failedModelEmpty');
		case 'model_failed':
			return msg('failedModel');
		default:
			return job.error || '';
	}
}

/** 1.83 (AP D): the reason a run of a task failed or was skipped, in words. */
export function runFailure(code?: string): string {
	if (!code) return '';
	return tOr('pa.run.error.' + code, code);
}
/** The status of a run as text; the symbol comes from runIcon (never colour alone). */
export function runStatus(status: string): string {
	return tOr('pa.run.status.' + status, status);
}
export function runIcon(status: string): IconName {
	switch (status) {
		case 'done':
			return 'check';
		case 'running':
			return 'clock';
		case 'waiting_approval':
			return 'lock';
		case 'skipped':
			return 'minus';
		case 'cancelled':
			return 'close';
		case 'paused':
			return 'pause';
		default:
			return 'warning';
	}
}
export function runTrigger(trigger: string): string {
	return tOr('pa.run.trigger.' + trigger, trigger);
}
export function taskState(state?: string): string {
	return state ? tOr('pa.task.state.' + state, state) : '';
}
