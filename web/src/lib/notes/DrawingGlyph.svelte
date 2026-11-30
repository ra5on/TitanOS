<script lang="ts">
	import { library, type SymbolID } from './drawing-library.ts';
	let { symbol }: { symbol: SymbolID } = $props();
</script>

<!-- Only SVGs bundled from the local Phosphor package enter this element. -->
<span class="glyph" data-glyph={symbol} aria-hidden="true">{@html library[symbol].icon}</span>

<style>
	.glyph,
	.glyph :global(svg) {
		display: block;
		width: 24px;
		height: 24px;
		flex: none;
	}
</style>
