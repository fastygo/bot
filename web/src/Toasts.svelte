<script lang="ts">
	import { Button, Card, CardContent, CardFooter, Text } from '../ui8kit/compose';
	import type { Messenger } from './lib/store.svelte';

	let { m }: { m: Messenger } = $props();
	const alerts = $derived(m.toasts.filter((t) => t.alert));
	const notes = $derived(m.toasts.filter((t) => !t.alert));
</script>

<div class="pointer-events-none fixed inset-x-0 top-4 z-50 flex flex-col items-center gap-2" aria-live="polite">
	{#each notes as t (t.id)}
		<div class="pointer-events-auto rounded bg-foreground px-4 py-2 text-sm text-background shadow-md">{t.text}</div>
	{/each}
</div>
{#each alerts.slice(0, 1) as t (t.id)}
	<div class="fixed inset-0 z-50 grid place-items-center bg-foreground/40 p-4" role="alertdialog" aria-modal="true">
		<Card class="w-full max-w-sm shadow-lg">
			<CardContent class="pt-6"><Text class="whitespace-pre-wrap">{t.text}</Text></CardContent>
			<CardFooter class="justify-end"><Button onclick={() => m.dismiss(t.id)}>OK</Button></CardFooter>
		</Card>
	</div>
{/each}
