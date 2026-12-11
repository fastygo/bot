<script lang="ts">
	import { Button, Card, CardContent, CardFooter, CardHeader, CardTitle, Checkbox, Input, Label, Stack, Text } from '../ui8kit/compose';
	import { api, type User } from './lib/api';
	import Avatar from './Avatar.svelte';
	import { displayName, type Messenger } from './lib/store.svelte';

	let { m, mode, onclose }: { m: Messenger; mode: 'private' | 'group'; onclose: () => void } = $props();
	let users = $state.raw<User[]>([]);
	let title = $state('');
	let picked = $state<string[]>([]);
	let newName = $state('');
	let error = $state('');

	api.users().then((u) => (users = u.filter((x) => x.id !== m.me?.id)));

	async function run(f: () => Promise<unknown>) {
		error = '';
		try {
			await f();
		} catch (e) {
			error = (e as Error).message;
		}
	}

	const open = (u: User) => run(async () => (await m.openPrivate(u.username), onclose()));
	const create = () => run(async () => (await m.createGroup(title, picked), onclose()));
	const addPerson = () =>
		run(async () => {
			const u = await api.createUser(newName.trim().toLowerCase(), newName.trim());
			users = [...users, u];
			newName = '';
		});
	function toggle(u: string) {
		picked = picked.includes(u) ? picked.filter((x) => x !== u) : [...picked, u];
	}
</script>

<div class="fixed inset-0 z-40 grid place-items-center bg-foreground/40 p-4" role="dialog" aria-modal="true" aria-label={mode === 'group' ? 'Новая группа' : 'Новый чат'}>
	<Card class="flex max-h-[85vh] w-full max-w-md flex-col shadow-lg">
		<CardHeader><CardTitle>{mode === 'group' ? 'Новая группа' : 'Новый чат'}</CardTitle></CardHeader>
		<CardContent class="min-h-0 flex-1 overflow-y-auto">
			<Stack gap="4">
				{#if mode === 'group'}
					<Stack gap="2">
						<Label for="gtitle">Название</Label>
						<Input id="gtitle" value={title} oninput={(e: Event) => (title = (e.currentTarget as HTMLInputElement).value)} placeholder="Семья, Команда…" />
					</Stack>
				{/if}
				<ul class="divide-y divide-border">
					{#each users as u (u.id)}
						<li>
							{#if mode === 'group'}
								<label class="flex cursor-pointer items-center gap-3 py-2">
									<Checkbox checked={picked.includes(u.username)} onchange={() => toggle(u.username)} />
									<Avatar name={displayName(u)} bot={u.is_bot} size="sm" />
									<span class="flex-1"><Text tag="span" size="sm">{displayName(u)}</Text> <Text tag="span" size="xs" class="text-muted-foreground">@{u.username}</Text></span>
								</label>
							{:else}
								<button type="button" class="flex w-full items-center gap-3 py-2 text-left hover:bg-accent" onclick={() => open(u)}>
									<Avatar name={displayName(u)} bot={u.is_bot} size="sm" />
									<span class="flex-1"><Text tag="span" size="sm">{displayName(u)}</Text> <Text tag="span" size="xs" class="text-muted-foreground">@{u.username}</Text></span>
								</button>
							{/if}
						</li>
					{/each}
				</ul>
				<Stack gap="2">
					<Label for="newp">Добавить человека (локальный аккаунт)</Label>
					<div class="flex gap-2">
						<Input id="newp" size="sm" value={newName} oninput={(e: Event) => (newName = (e.currentTarget as HTMLInputElement).value)} placeholder="alice" />
						<Button size="sm" variant="outline" disabled={!newName.trim()} onclick={addPerson}>Добавить</Button>
					</div>
				</Stack>
				{#if error}<Text size="sm" class="text-destructive">{error}</Text>{/if}
			</Stack>
		</CardContent>
		<CardFooter class="justify-end gap-2">
			<Button variant="ghost" onclick={onclose}>Отмена</Button>
			{#if mode === 'group'}<Button disabled={!title.trim()} onclick={create}>Создать</Button>{/if}
		</CardFooter>
	</Card>
</div>
