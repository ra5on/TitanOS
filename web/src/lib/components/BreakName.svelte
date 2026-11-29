<script lang="ts">
	// 1.46 (§127): a name that breaks only at its separators (lib/image-parts.ts):
	// each part is one piece, with a break opportunity after it. A single part
	// longer than the whole line (a 64-letter id) still breaks inside, so the
	// page never scrolls sideways.
	import { breakParts, IMAGE_BREAKS, NAME_BREAKS } from '#lib/image-parts.ts';

	let {
		text,
		image = false,
		breaks,
	}: { text: string; image?: boolean; breaks?: string } = $props();
	const parts = $derived(breakParts(text, breaks ?? (image ? IMAGE_BREAKS : NAME_BREAKS)));
</script>

{#each parts as part, i (i)}{#if i > 0}<wbr />{/if}<span class="part">{part}</span>{/each}

<style>
	.part {
		display: inline-block;
		max-width: 100%;
		overflow-wrap: anywhere;
		white-space: pre-wrap;
	}
</style>
