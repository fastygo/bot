<script lang="ts">
	import { api } from './lib/api';
	import Login from './Login.svelte';
	import MessengerView from './Messenger.svelte';

	let state = $state<'loading' | 'in' | 'out'>('loading');

	api.authMe().then(
		() => (state = 'in'),
		() => (state = 'out')
	);
</script>

{#if state === 'in'}
	<MessengerView />
{:else if state === 'out'}
	<Login />
{/if}
