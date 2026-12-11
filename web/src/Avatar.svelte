<script lang="ts">
	import { initials } from './lib/store.svelte';

	let { name, bot = false, size = 'md' }: { name: string; bot?: boolean; size?: 'sm' | 'md' } = $props();
	const hue = $derived([...name].reduce((h, ch) => (h * 31 + ch.charCodeAt(0)) % 5, 0));
	const tones = ['bg-primary text-primary-foreground', 'bg-secondary text-secondary-foreground', 'bg-accent text-accent-foreground', 'bg-muted text-foreground', 'bg-chart-2 text-primary-foreground'];
</script>

<span
	class={['inline-grid shrink-0 place-items-center rounded-full font-semibold', size === 'sm' ? 'size-8 text-xs' : 'size-10 text-sm', tones[hue]]}
	aria-hidden="true"
>
	{bot ? '🤖' : initials(name)}
</span>
