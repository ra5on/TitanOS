// Thin wrapper around fetch for the titand API.

import { activeNode, apiPath } from './cluster-node.ts';
import type { Virtualization } from './hwcheck.ts';
import { RESTART_WAIT_MS, restartPause, waitForNode } from './node-restart.ts';

export class ApiError extends Error {
	readonly status: number;
	readonly code: string;
	readonly retryAfter: number;
	constructor(
		status: number,
		/** Machine-readable reason, e.g. "invalid_credentials". Translated via `error.<code>`. */
		code: string,
		message: string,
		retryAfter = 0,
	) {
		super(message);
		this.status = status;
		this.code = code;
		this.retryAfter = retryAfter;
	}
}

type Body = Record<string, unknown> | Blob | FormData | undefined;

/**
 * A raw request to the API of the chosen node, for what is no JSON exchange:
 * streams, chunked uploads, probes. A lost connection rejects as fetch does
 * (callers that retry tell it apart from an ApiError); an error answer is
 * returned as it is, see responseError.
 */
/**
 * 1.07: what offline.svelte.ts hooks in – whether the NAS is lost, and the
 * answers it keeps for the view without the NAS. Set from there, so that
 * this file stays plain TypeScript (its Node tests import it).
 */
export const offlineHooks = {
	lost: (): boolean => false,
	markLost: (): void => {},
	markBack: (): void => {},
	note: (_path: string, _data: unknown): void => {},
};

export function apiFetch(path: string, init: RequestInit = {}): Promise<Response> {
	return fetch(apiPath(agentProfilePath(path)), { credentials: 'same-origin', ...init });
}

// PLAN 91: owners and administrators look after the agent's profile of Home
// Assistant with the agent's own page. While that is open, every request
// to the agent names the profile; titand then answers for the profile
// instead of the account (requireAgent).
let agentProfile = '';
/** '' is the account itself, 'assist' the profile of Home Assistant. */
export function setAgentProfile(profile: '' | 'assist') {
	agentProfile = profile;
}
/** The path with the open profile of the agent, for requests and links. */
export function agentProfilePath(path: string): string {
	if (!agentProfile || !/(^|\/)agent\//.test(path)) return path;
	return `${path}${path.includes('?') ? '&' : '?'}profile=${agentProfile}`;
}

// A 423 "locked" answer means the session is locked (lock.svelte.ts, which
// registers here: importing it would make a cycle).
let onLocked: (() => void) | null = null;
/** Sets what happens when the NAS answers that the session is locked. */
export function setLockedHandler(handler: (() => void) | null) {
	onLocked = handler;
}

/** The ApiError of an answer that is not ok, from titand's JSON error body when there is one. */
export async function responseError(res: Response): Promise<ApiError> {
	let code = 'internal';
	let message = `HTTP ${res.status}`;
	let retryAfter = 0;
	try {
		const data = await res.json();
		code = data.error.code ?? code;
		message = data.error.message ?? message;
		retryAfter = data.error.retryAfter ?? 0;
	} catch {
		// Not a JSON error body, e.g. an answer from a proxy.
	}
	// Seconds from the Retry-After header when the body names none (T-Mail's checks, 1.05).
	if (!retryAfter) retryAfter = Number(res.headers.get('Retry-After')) || 0;
	// Another node of the cluster that does not know the route runs an
	// older version: say so instead of "not found".
	if (
		res.status === 404 &&
		code === 'not_found' &&
		message === 'no such API endpoint' &&
		activeNode()
	)
		code = 'cluster_feature_missing';
	if (res.status === 423 && code === 'locked') onLocked?.();
	return new ApiError(res.status, code, message, retryAfter);
}

/** The file name a Content-Disposition header gives, if any. */
export function dispositionName(header: string | null): string {
	return /filename="([^"]+)"/.exec(header ?? '')?.[1] ?? '';
}

/** Hands a blob to the browser to save under a name. */
export function saveBlob(blob: Blob, name: string, host?: Document) {
	const link = (host ?? document).createElement('a');
	link.href = URL.createObjectURL(blob);
	link.download = name;
	// WebKit can lose a blob download started inside a desktop app iframe.
	host?.body.append(link);
	link.click();
	if (host) link.remove();
	setTimeout(() => URL.revokeObjectURL(link.href), 10_000);
}

/**
 * Downloads an API answer as a file: fetched as a blob first, so a failure
 * becomes an ApiError instead of an error page in the browser. The file gets
 * `name`, or with `serverName` the name titand sends (`name` if it sends none).
 */
async function download(
	path: string,
	name: string,
	options: { serverName?: boolean; signal?: AbortSignal } = {},
): Promise<void> {
	let res: Response;
	try {
		res = await apiFetch(path, { signal: options.signal });
	} catch {
		throw new ApiError(0, 'unreachable', 'titand is not reachable');
	}
	if (!res.ok) throw await responseError(res);
	const blob = await res.blob();
	saveBlob(
		blob,
		(options.serverName && dispositionName(res.headers.get('Content-Disposition'))) || name,
	);
}

async function request<T>(
	method: string,
	path: string,
	body?: Body,
	signal?: AbortSignal,
): Promise<T> {
	const init: RequestInit = { method, signal };
	if (body instanceof Blob || body instanceof FormData) {
		init.body = body;
	} else if (body !== undefined) {
		init.body = JSON.stringify(body);
		init.headers = { 'Content-Type': 'application/json' };
	}

	// 1.07: while the NAS does not answer, a change is not sent at all – it
	// fails at once and says so; nothing waits in a queue (offline.svelte.ts).
	if (offlineHooks.lost() && method !== 'GET' && method !== 'HEAD')
		throw new ApiError(0, 'nas_unreachable', 'the NAS is not reachable');

	let res: Response;
	// A node of the cluster that is starting again refused the connection,
	// so the request never reached it: wait and ask again (node-restart.ts).
	const started = Date.now();
	let stopWaiting: (() => void) | undefined;
	try {
		for (;;) {
			try {
				res = await apiFetch(path, init);
			} catch {
				if (!signal?.aborted) offlineHooks.markLost();
				throw new ApiError(0, 'unreachable', 'titand is not reachable');
			}
			offlineHooks.markBack();
			if (res.status !== 503 || Date.now() - started > RESTART_WAIT_MS || signal?.aborted) break;
			const answer = await res
				.clone()
				.json()
				.catch(() => null);
			if (answer?.error?.code !== 'cluster_restarting') break;
			stopWaiting ??= waitForNode();
			await new Promise<void>((resolve) => {
				const timer = setTimeout(resolve, restartPause(Number(answer.error.retryAfter)));
				signal?.addEventListener(
					'abort',
					() => {
						clearTimeout(timer);
						resolve();
					},
					{ once: true },
				);
			});
		}
	} finally {
		stopWaiting?.();
	}

	if (!res.ok) throw await responseError(res);
	// Many actions answer without a body (201, 202, 204).
	const text = await res.text();
	if (!text) return undefined as T;
	if (!res.headers.get('content-type')?.toLowerCase().includes('application/json')) {
		throw new ApiError(res.status, 'invalid_response', 'Expected a JSON API response');
	}
	let data: T;
	try {
		data = JSON.parse(text) as T;
	} catch {
		throw new ApiError(res.status, 'invalid_response', 'Invalid JSON API response');
	}
	// What the installed app shows without the NAS (allow-list, offline.svelte.ts).
	if (method === 'GET' && !activeNode()) offlineHooks.note(path, data);
	return data;
}

// The answer type is never guessed from where the result goes: without a type
// argument it is `unknown`, so every read names what it expects (api.get<Share[]>).
export const api = {
	get: <T = unknown>(path: string, signal?: AbortSignal): Promise<NoInfer<T>> =>
		request<T>('GET', path, undefined, signal),
	post: <T = unknown>(path: string, body?: Body, signal?: AbortSignal): Promise<NoInfer<T>> =>
		request<T>('POST', path, body, signal),
	put: <T = unknown>(path: string, body?: Body): Promise<NoInfer<T>> =>
		request<T>('PUT', path, body),
	patch: <T = unknown>(path: string, body?: Body): Promise<NoInfer<T>> =>
		request<T>('PATCH', path, body),
	delete: <T = unknown>(path: string, body?: Body): Promise<NoInfer<T>> =>
		request<T>('DELETE', path, body),
	download,
};

export type Role = 'owner' | 'admin' | 'user';

export type User = { name: string; role: Role; twoFactor: boolean };

export type Session = {
	configAvailable: boolean;
	setupRequired: boolean;
	user: User | null;
	hostname: string;
	version?: string;
	/** The session is locked (lock screen); user names who may unlock it. */
	locked?: boolean;
	/** While locked: the account has a passkey for this address. */
	passkey?: boolean;
	/** The account's automatic lock in minutes, 0 = off. */
	lockMinutes?: number;
};

export type Accelerator = {
	address: string;
	name: string;
	vendor: string;
	kind: string;
	driver: string;
	state: 'ready' | 'driver_missing' | 'vm' | 'suspended';
	usagePercent: number | null;
	temperatureC: number | null;
	powerWatts: number | null;
	memoryUsedBytes: number | null;
	memoryTotalBytes: number | null;
	frequencyMHz: number | null;
	pState: string;
	engines: { name: string; usagePercent: number }[];
	history: (number | null)[];
};

export type DashboardNetwork = {
	interface: string;
	ipv4: string;
	ipv4Addresses: string[];
	ipv6Addresses: string[];
	gateway: string;
	gateway6: string;
	speedMbps: number;
	mac: string;
	mtu: number;
	state: string;
	rxBytesPerSecond: number;
	txBytesPerSecond: number;
};

export type SystemInfo = {
	inventory?: { mainboard: string; bios: string };
	accelerators: Accelerator[];
	hostname: string;
	version: string;
	kernel: string;
	uptimeSeconds: number;
	cpu: {
		model: string;
		threads: number;
		usagePercent: number;
		threadUsage?: { id: string; usagePercent: number | null }[];
		/** What the CPU packages draw (RAPL); null when unknown. */
		powerWatts?: number | null;
	};
	memory: {
		totalBytes: number;
		usedBytes: number;
		freeBytes: number;
		availableBytes: number;
		cacheBytes?: number;
		dirtyBytes?: number;
		writebackBytes?: number;
		reserveBytes?: number;
		lowAvailable?: boolean;
		pressure?: { someAvg10: number; fullAvg10: number };
	};
	temperatures: Temperature[];
	image: {
		slot: string;
		sizeBytes: number;
		overlayUsedBytes: number;
		overlayTotalBytes: number;
	} | null;
	stick: { label: string; present: boolean };
	network: DashboardNetwork | null;
	networks: DashboardNetwork[];
	/** Seconds a network change on trial has left to be confirmed; 0 if there is none. */
	networkPendingSeconds: number;
	/** Number of the newest message; 0 if there is none or the account may not see them. */
	notificationsLatest: number;
	/** 1.13: the newest hint of a reminder of the account's events ("<epoch>-<seq>"). */
	remindersLatest?: string;
};

export type Preferences = {
	shares: Record<string, unknown> | null;
	files: Record<string, unknown> | null;
	docker: Record<string, unknown> | null;
	vnc: Record<string, unknown> | null;
	sound: Record<string, unknown> | null;
	appearance: Record<string, unknown> | null;
	dashboard: Record<string, unknown> | null;
	bell: Record<string, unknown> | null;
	/** Dismissed one-time hints; missing on NAS versions before it. */
	hints?: Record<string, unknown> | null;
	/** The desktop of the account (PLAN 61); lockMinutes is the automatic lock. */
	desktop?: Record<string, unknown> | null;
	/** PLAN 66: standard apps per file type; missing on NAS versions before it. */
	fileapps?: Record<string, unknown> | null;
	/** PLAN 72: standard Docker apps per file type; missing before 0.69. */
	fileappsdocker?: Record<string, unknown> | null;
	/** 1.13: the order of the side bars of Mail, Kontakte, Kalender; missing before 1.13. */
	order?: Record<string, unknown> | null;
	/** 1.15: Kontakte – the own card ("Meine Karte"). */
	contacts?: { me?: string } | null;
};

export type Temperature = {
	id: string;
	chip: string;
	label: string;
	device: string;
	celsius: number | null;
	criticalC: number | null;
};

export type DiskRole = 'stick' | 'member' | 'free' | 'used';
export type MemberState = 'active' | 'rebuilding' | 'faulty' | 'spare';
export type VolumeState =
	'ok' | 'degraded' | 'rebuilding' | 'syncing' | 'checking' | 'failed' | 'missing';
export type RaidLevel = 'raid0' | 'raid1' | 'raid5' | 'raid6' | 'raid10';
/** Profiles of a Btrfs volume (internal/storage btrfsLayouts). */
export type BtrfsProfile = 'single' | 'raid1' | 'raid1c3';
export type Filesystem = 'ext4' | 'xfs' | 'btrfs';

export type Disk = {
	identity?: string;
	unavailableReason?: 'stick' | 'volume' | 'mounted' | 'testing' | 'small' | 'vm';
	name: string;
	path: string;
	model: string;
	serial: string;
	sizeBytes: number;
	kind: 'hdd' | 'ssd' | 'nvme' | 'usb';
	role: DiskRole;
	volume?: string;
	memberState?: MemberState;
	contents?: string[];
	mounted?: boolean;
	/** A test of the disk is running; nothing else may use it meanwhile. */
	testing?: boolean;
	smart: {
		healthy: boolean;
		temperatureC: number;
		powerOnHours: number;
		errors: number;
		rotationRate: number;
		wearPercent: number;
	} | null;
};

export type Volume = {
	name: string;
	level: RaidLevel;
	filesystem: Filesystem;
	mountPoint: string;
	mounted: boolean;
	state: VolumeState;
	sizeBytes: number;
	usedBytes: number;
	raidDisks: number;
	members: { disk: string; state: MemberState }[];
	sync: { percent: number; speedBytesPerSecond: number; remainingSeconds: number } | null;
	mismatches: number;
	/** Btrfs: every disk is there, but part of the data has fewer copies than the profile (state degraded). */
	unmirrored?: boolean;
	/** Btrfs: every disk is there, one holds old copies until a check has renewed them; also set while it runs. */
	outdated?: boolean;
	/** Btrfs: disks that came back with old copies; VM disks on them may be old until one is rebuilt or checked. */
	returned?: ReturnedDisk[];
	/** Ordered or running rebuild of a returned disk (storage btrfs_rebuild.go). */
	rebuild?: DiskRebuild;
	/** Limits for shares: ext4/XFS only, switched on take effect at the next start. */
	shareQuotas: 'unsupported' | 'off' | 'pending' | 'active';
	shareQuotasError?: string;
	/** SSD cache of an mdadm volume (internal/storage cache.go). */
	cache?: VolumeCache;
	/** LUKS2 encryption (internal/storage crypt.go), set for encrypted volumes. */
	encryption?: VolumeEncryption;
	/** Rebuild speed of the RAID array (storage/syncspeed.go); missing for Btrfs and RAID 0. */
	syncSpeed?: SyncSpeed;
};

export type ReturnedDisk = {
	id: string;
	model: string;
	serial: string;
	found: string;
	/** When a person confirmed the VMs; the disk is only remembered then. */
	checked?: string;
};

/** asked: cleared at the next start; erasing, erased: the rebuild has begun. */
export type DiskRebuild = {
	id: string;
	state: 'asked' | 'erasing' | 'erased';
	asked: string;
	model: string;
	serial: string;
};

export type SyncSpeed = 'gentle' | 'normal' | 'fast';

export type VolumeEncryption = {
	/** Waits for its password; nothing on it runs. */
	locked: boolean;
	members: number;
	unlocked: number;
	/** Key slots in use; 0 while not known. */
	passwords: number;
	retryAfterSeconds?: number;
};

export type CacheMode = 'writethrough' | 'writeback';
export type VolumeCache = {
	mode: CacheMode;
	disk: string;
	active: boolean;
	missing: boolean;
	removing: boolean;
	usedBlocks: number;
	totalBlocks: number;
	dirtyBlocks: number;
	readHitRate: number;
	blockBytes: number;
};

/** Where the effective idle time comes from: the default, the volume or the disk's own value. */
export type DiskSleepOrigin = 'default' | 'volume' | 'disk';
export type DiskSleepVolume = {
	name: string;
	/** null inherits the default; 0 never sleeps. */
	override: number | null;
	effective: number;
	origin: DiskSleepOrigin;
};
export type DiskSleepDisk = {
	/** Serial or WWN based; empty when the disk has no unique identity (inherits only). */
	id: string;
	name: string;
	model: string;
	serial: string;
	sizeBytes: number;
	volume?: string;
	override: number | null;
	effective: number;
	origin: DiskSleepOrigin;
	state: 'asleep' | 'active';
	/** RFC 3339: since when asleep, or when last woken while active; absent when unknown. */
	since?: string;
	/** The last wakes from standby with what woke the disk, newest first (at most 20). */
	wakes?: DiskWake[];
	/** How often the disk woke today and on the last days (local time of the NAS). */
	wakesToday?: number;
	wakeDays?: { day: string; count: number }[];
	error?: string;
};
/** Why a volume was touched: a code the interface translates and a value (job, account, share). */
export type DiskWakeCause = { code: string; detail?: string };
/** One wake of a sleeping disk; causes is never empty ("unknown" when it was not TitanOS). */
export type DiskWake = { at: string; causes: DiskWakeCause[] };
export type DiskSleepUnavailable = {
	name: string;
	model: string;
	sizeBytes: number;
	volume?: string;
	reason: 'ssd' | 'nvme' | 'removable' | 'stick' | 'name' | 'transport';
};
export type DiskSleepStatus = {
	idleMinutes: number;
	/** Overrides by volume name and by disk id; a missing entry inherits. */
	volumes?: Record<string, number>;
	disks?: Record<string, number>;
	available: boolean;
	errors: { disk: string; message: string }[];
	/** True when the disks could be listed, also if the lists are empty. */
	listed?: boolean;
	/** Disks that cannot sleep, with the reason. */
	unavailable?: DiskSleepUnavailable[];
	/** Only present when the disks could be listed. */
	volumeStatus?: DiskSleepVolume[];
	diskStatus?: DiskSleepDisk[];
	missingVolumes?: string[];
	missingDisks?: string[];
};
export type StorageStatus = { disks: Disk[]; volumes: Volume[]; diskSleep: DiskSleepStatus };

export type Account = {
	name: string;
	role: Role;
	created: string;
	smbReady: boolean;
	twoFactor: boolean;
	/** Locked: no login anywhere; files, shares and rights stay. */
	disabled: boolean;
	disabledAt?: string;
	disabledBy?: string;
};

export type AccessLevel = 'ro' | 'rw';

export type Share = {
	name: string;
	volume: string;
	smb: boolean;
	nfs: { enabled: boolean; clients: string[] | null; mode?: 'off' | 'ro' | 'rw' };
	access: Record<string, AccessLevel>;
	guest: boolean;
	browseable: boolean;
	recycle: { enabled: boolean; days: number };
	timeMachine: { enabled: boolean; sizeGB: number };
	/** Most the share may hold in bytes; absent for no limit. */
	quota?: number;
	quotaID?: number;
	quotaStatus?: ShareQuotaStatus;
	/** Btrfs snapshots as "Previous Versions" in Windows. */
	previousVersions?: boolean;
	/** Ransomware guard over SMB; guardLocked is set by the NAS only. */
	guard?: boolean;
	guardLocked?: { at: string; user: string; reason: string; files: number };
	/** Every account sees only its own folder (share of the KI-Agent, PLAN 49). */
	perUser?: boolean;
	path: string;
	available: boolean;
};

export type ShareQuotaStatus = {
	state: 'pending' | 'applying' | 'active' | 'error';
	used: number;
	limit: number;
	error?: string;
};

export type FileRoot = {
	id: string;
	name: string;
	kind: 'share' | 'volume' | 'usb' | 'stick';
	writable: boolean;
	recycle: boolean;
	recycleDays?: number;
	/** Volumes: folders of shares on it whose recycle bin is on. */
	bins?: string[];
	/** Text files can be saved although the root is read-only (the stick). */
	editable?: boolean;
	totalBytes: number;
	freeBytes: number;
	/** The full-text index covers (part of) this root. */
	indexed?: boolean;
};

export type CopyJob = {
	durable?: boolean;
	blocked?: boolean;
	waiting?: boolean;
	paused?: boolean;
	priority?: number;
	rate?: number;
	operation?: string;
	retryable?: boolean;
	id: string;
	move: boolean;
	state: 'running' | 'done' | 'failed' | 'cancelled';
	from: string;
	to: string;
	dir: string;
	names: string[];
	files: number;
	done: number;
	bytes: number;
	copied: number;
	current: string;
	error: string;
	/** Why a job stopped (copy jobs), see files.copyError.* */
	errorCode?: string;
	/** Still walking the selection. */
	planning?: boolean;
	conflict?: string;
	/** Entries not transferred, entries a move left at the source, identical files left alone. */
	failed?: number;
	kept?: number;
	identical?: number;
	/** The first of the failed and kept entries, with a code (files.copyProblem.*). */
	problems?: { path: string; code: string }[];
	/** A saved job after a restart of the NAS: no retry, copy the missing files instead. */
	rebooted?: boolean;
};

export type UsbDevice = {
	transport?: string;
	busy?: boolean;
	readOnly?: boolean;
	id: string;
	name: string;
	label: string;
	model: string;
	fsType: string;
	size: number;
	supported: boolean;
	mounted: boolean;
	mount: string;
	freeBytes: number;
	root: string;
};

export type FileEntry = { name: string; dir: boolean; size: number; modified: string };

export type UploadStatus = {
	id: string;
	offset: number;
	size: number;
	name: string;
	busy?: boolean;
};

export type DockerContainer = {
	id: string;
	name: string;
	image: string;
	state: 'running' | 'exited' | 'created' | 'restarting' | 'paused' | 'dead';
	since: string;
	ports: { host: number; container: number; protocol: string }[];
	app: string;
	service: string;
	managed: boolean;
	cpuPercent: number;
	memoryBytes: number;
	cpuHistory: number[];
	/** Value of the label titanos.webui: a host port, a port with a path or a URL. */
	webui: string;
	publicUrl: string;
	/** The app's own HTTPS name through TitanOS, e.g. https://immich.nas.local; missing without one. */
	proxyUrl?: string;
	/** The app's own device in the tailnet, e.g. https://immich.tail1234.ts.net, while it runs. */
	tailnetUrl?: string;
	icon: string;
	updateAvailable: boolean;
	/** Uses the NAS network directly (no published ports). */
	hostNetwork?: boolean;
	updateState?: 'not_checked' | 'pinned' | 'failed' | 'current' | 'available';
	updateError?: string;
};

/** The HTTPS name of one app or target (GET /docker/proxy). For a target, app is its id. */
export type AppProxyRoute = {
	app: string;
	enabled: boolean;
	name: string;
	aliases?: string[];
	short?: boolean;
	host?: string;
	port: number;
	scheme: 'http' | 'https';
	verifyTLS?: boolean;
	localOnly?: boolean;
	networks?: string[];
	tailscale?: boolean;
	tailscaleName?: string;
	/** Switched on by "Im Tailnet veröffentlichen": leaving the tailnet switches it off again. */
	tailnetOnly?: boolean;
	/** Full domains of their own, e.g. photos.example.org. */
	domains?: string[];
	urls: string[];
	/** Made automatically for an app with a WebUI (PLAN 61); kept in RAM only. */
	auto?: boolean;
	/** The route's own device in the tailnet (0.30.0 and later). */
	tailnet?: {
		state: 'starting' | 'login' | 'running' | 'https-off' | 'stopped' | 'error';
		url?: string;
		error?: string;
	};
};

export type AppProxyStatus = {
	domain?: string;
	suffixes: string[];
	apps: AppProxyRoute[];
	// Fields of 0.30.0; an older titand does not send them.
	localName?: string;
	defaultLocalName?: string;
	mdns?: boolean;
	off?: boolean;
	targets?: AppProxyRoute[];
	tailnet?: { available: boolean; keySet: boolean };
	/** "Automatisch für alle Apps mit WebUI" (PLAN 61). */
	auto?: boolean;
};

export type DockerStatus = {
	settings: { enabled: boolean; volume: string };
	running: boolean;
	version: string;
	containers: DockerContainer[];
	apps: string[];
	/** `code` (1.03): a known cause of a failed job, e.g. "timeout" (lib/job-code.ts). */
	jobs: Record<string, { state: 'running' | 'done' | 'failed'; output: string; code?: string }>;
	updatesChecked: string;
};

export type AppSource = {
	id: string;
	name: string;
	url: string;
	builtin: boolean;
	format: 'titanos' | 'casaos' | 'compose' | '';
	count: number;
	updated: string;
	/** Why the last fetch failed: unreachable, empty. */
	error: string;
};

export type CatalogApp = {
	icon: string;
	id: string;
	source: string;
	name: string;
	category: string;
	/** Language to text; a template with a single text uses the key "". */
	description: Record<string, string>;
	image: string;
	services: number;
	/** Runs once per account, set up by TitanOS itself (Kyce): never installed for the whole NAS. */
	perAccount?: string;
};

export type AppStore = { sources: AppSource[]; apps: CatalogApp[] };

export type VMDisk = {
	file: string;
	format: 'qcow2' | 'raw';
	sizeBytes: number;
	volume: string;
	/** Set for an existing image used as it is, or a whole disk (/dev/disk/by-id/…). */
	path?: string;
	/** The image this disk is being copied from. */
	source?: string;
};

export type VMFolder = { path: string; tag: string; readOnly: boolean };

export type VM = {
	directory?: string;
	name: string;
	displayName?: string;
	description: string;
	template: 'linux' | 'windows' | 'other';
	memoryMiB: number;
	vcpus: number;
	volume: string;
	disks: VMDisk[];
	iso: string;
	virtioISO?: string;
	autostart: boolean;
	/** Logical CPUs the vCPUs are tied to; empty lets Linux decide. */
	cpuPin: number[] | null;
	exclusive: boolean;
	folders: VMFolder[] | null;
	tpm: boolean;
	secureBoot: boolean;
	firmware?: 'uefi' | 'bios';
	pci: string[] | null;
	autoGPU?: boolean;
	usb: string[] | null;
	/** "bridge" for an address of its own in the network, otherwise "user". */
	network: 'user' | 'bridge' | `network:${string}`;
	mac: string;
	/** Set while disks are copied, or if that failed. */
	job: { operation?: string; state: 'running' | 'failed'; text: string } | null;
	state: 'running' | 'stopped';
	/** False while a volume of the VM is not mounted. */
	available: boolean;
	/** Load in percent of the VM's own vCPUs. */
	cpuPercent: number;
	/** Paused by QEMU after a disk error on the NAS; "resume" goes on. */
	ioError?: boolean;
	/** Held after an interrupted backup until its disks are repaired (PLAN 80-2). */
	backupHeld?: boolean;
	/** Its disks may be out of date: TitanOS does not start it by itself, a person only after a warning. */
	oldDisks?: boolean;
	/** RAM of the NAS the VM occupies right now. */
	memoryBytes: number;
	since: string;
	/** Start and shut down at set times; missing means none. */
	powerSchedule?: import('./vm-schedule.ts').VMPowerSchedule;
	/** Next scheduled start/stop and what waits, while a schedule is on. */
	schedule?: import('./vm-schedule.ts').VMScheduleView;
};

export type VMStatus = {
	networks?: import('./network.ts').NASNetwork[];
	/** Whether the machine has hardware virtualization. */
	kvm: boolean;
	/** Whether the bridge is set up that gives VMs an address of their own. */
	bridge: boolean;
	host: {
		cpus: number;
		memoryBytes: number;
		usedMemoryBytes: number;
		availableMemoryBytes?: number;
		cpuModel: string;
	};
	vms: VM[];
};

/** A copy of VM settings (vm.json) on a mounted volume whose VM this NAS does not know. */
export type VMAdoptCandidate = {
	volume: string;
	directory: string;
	name: string;
	displayName?: string;
	description?: string;
	template: string;
	firmware?: string;
	memoryMiB: number;
	vcpus: number;
	disks: string[];
	created: string;
	/** The VM was removed while its disks were kept. */
	removed: boolean;
	removedAt?: string;
	/** Another VM has this name; a new one must be chosen. */
	nameTaken: boolean;
	/** Codes of what is changed on taking it over (see vms.adopt.change.*). */
	dropped: string[];
	/** Volumes the VM needs that are not mounted. */
	missing: string[];
};

export type VMAdoptResult = { name: string; changes: string[] };

export type HostCPU = { id: number; kind: '' | 'p' | 'e'; siblings: number[]; usedBy: string[] };
export type DiskImage = {
	path: string;
	format: string;
	virtualBytes: number;
	actualBytes: number;
	usedBy: string;
};
export type WholeDisk = { path: string; device: string; usedBy: string };
export type VMHost = {
	cpus: HostCPU[];
	images: DiskImage[];
	disks: WholeDisk[];
	/** VT-x/AMD-V and IOMMU; older titand leave it out. */
	virt?: Virtualization | null;
};

export type PCIDevice = {
	address: string;
	vendor: string;
	device: string;
	vendorName: string;
	kind: 'igpu' | 'gpu' | 'npu';
	driver: string;
	iommuGroup: number;
	/** The display the firmware used: the console of the NAS. */
	primary: boolean;
	companions: string[];
	passable: boolean;
	/** Why it cannot be handed to a VM: no_iommu, shared_group, npu. */
	reason: string;
};
export type USBDevice = {
	id: string;
	name: string;
	port: string;
	stick: boolean;
	duplicate: boolean;
};
export type Hardware = {
	hardware: { iommu: boolean; pci: PCIDevice[]; usb: USBDevice[] };
	usedBy: Record<string, string[]>;
};

/** The packet filter (internal/firewall), settings version 2. */
/** The built-in zones; own zones have IDs like "z3k9". */
export type FirewallBuiltinZone = 'home' | 'vpn' | 'internet' | 'docker';
export type FirewallZones = Record<'home' | 'vpn' | 'internet', boolean>;
export type FirewallZoneDef = {
	id: string;
	/** Name of an own zone; the built-in ones are named by the page. */
	name?: string;
	builtin?: boolean;
	/** net:<id>, docker:<name>, vm:<device>. */
	networks: string[];
	sources: string[];
};
export type FirewallPolicy = {
	action: 'allow' | 'deny';
	protocol: 'tcp' | 'udp' | 'any';
	ports?: string;
	service?: string;
	app?: string;
	source?: string;
	destination?: string;
	comment?: string;
	disabled?: boolean;
};
/** to: 'nas', 'apps' or the ID of a zone. */
export type FirewallCell = {
	from: string;
	to: string;
	policies: FirewallPolicy[];
	default: 'allow' | 'deny';
};
export type FirewallAutoBlock = {
	enabled: boolean;
	attempts: number;
	within: number;
	minutes: number;
	permanent: boolean;
	exemptLocal: boolean;
	exempt: string[];
};
export type FirewallConfig = {
	enabled: boolean;
	zones: FirewallZoneDef[];
	cells: FirewallCell[];
	autoBlock: FirewallAutoBlock;
};
export type FirewallNetwork = {
	id: string;
	kind: 'network' | 'docker' | 'vm' | 'dockerlan';
	name: string;
	device?: string;
	parent?: string;
	subnets: string[];
	missing?: boolean;
};
export type FirewallService = {
	id: string;
	ports: { protocol: 'tcp' | 'udp' | 'icmp'; ports: string[] | null }[];
	default: FirewallZones;
};
export type FirewallApp = {
	key: string;
	name: string;
	ports: { port: number; protocol: string }[];
	hostNetwork?: boolean;
};
export type FirewallBlock = {
	address: string;
	since: string;
	until?: string;
	source: string;
	attempts: number;
};
export type FirewallDrop = {
	at: string;
	source: string;
	/** A zone ID or 'blocked'. */
	zone: string;
	protocol: string;
	port?: number;
	app?: boolean;
	forward?: boolean;
	destination?: string;
	interface?: string;
	out?: string;
};
export type FirewallStatus = {
	config: FirewallConfig;
	pending: FirewallConfig | null;
	pendingSeconds: number;
	active: boolean;
	error?: string;
	services: FirewallService[];
	apps: FirewallApp[];
	homeNetworks: string[] | null;
	vpnNetworks: string[] | null;
	networks: FirewallNetwork[];
	dockerError?: string;
	clientAddress: string;
	clientZone: string;
	blocked: FirewallBlock[];
	recent: FirewallDrop[];
};
