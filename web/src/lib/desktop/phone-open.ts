import { goto } from '$app/navigation';
import type { Program } from './programs.svelte.ts';
import { markOpening } from './phone-motion.ts';
import { isNodApp } from './direct.ts';

export function openPhoneProgram(program: Program, icon?: HTMLElement | null) {
	markOpening(program.key, icon ?? null);
	if (program.kind === 'webapp')
		return goto('/', { state: { webapp: { id: program.key.slice(7) } } });
	// 1.80: a Nod that does not run opens its page, which says why (starting,
	// failed, locked) and shows Nod as soon as it runs.
	if (program.kind === 'docker' && isNodApp(program.key.slice(7)) && program.badge?.dot !== 'on')
		return goto('/nod');
	if (program.kind === 'docker') return goto('/', { state: { remote: program.key } });
	return goto(program.key === 'app:mail' ? '/mail?a=*&f=inbox' : program.href);
}
