<script lang="ts">
	import { untrack } from 'svelte';
	import { Badge, Button, Card, CardContent, CardFooter, CardHeader, CardTitle, Input, Stack, Text } from '../ui8kit/compose';
	import { api, type Chat, type User } from './lib/api';
	import Avatar from './Avatar.svelte';
	import { chatTitle, displayName, type Messenger } from './lib/store.svelte';

	let { m, chat, onclose }: { m: Messenger; chat: Chat; onclose: () => void } = $props();
	let full = $state.raw<Chat>(untrack(() => chat)); // a snapshot, reloaded below
	let users = $state.raw<User[]>([]);
	let add = $state('');
	let error = $state('');
	const roles: Record<string, string> = { creator: 'создатель', administrator: 'админ', member: 'участник' };
	const admin = $derived(full.role === 'creator' || full.role === 'administrator');
	const candidates = $derived(users.filter((u) => !full.members?.some((x) => x.user.id === u.id)));

	const reload = async () => (full = await api.chat(chat.id));
	reload();
	api.users().then((u) => (users = u));

	async function run(f: () => Promise<unknown>) {
		error = '';
		try {
			await f();
			await reload();
		} catch (e) {
			error = (e as Error).message;
		}
	}
</script>

<div class="fixed inset-0 z-40 flex justify-end bg-foreground/40" role="dialog" aria-modal="true" aria-label="О чате">
	<Card class="flex h-full w-full max-w-sm flex-col rounded-none shadow-lg">
		<CardHeader class="flex flex-row items-center gap-3">
			<Avatar name={chatTitle(full)} bot={full.type === 'private' && !!full.peer?.is_bot} />
			<div class="min-w-0 flex-1">
				<CardTitle class="truncate">{chatTitle(full)}</CardTitle>
				<Text size="xs" class="text-muted-foreground">{full.type === 'group' ? `группа · ${full.members_count} участн.` : `@${full.peer?.username}`}</Text>
			</div>
		</CardHeader>
		<CardContent class="min-h-0 flex-1 overflow-y-auto">
			<Stack gap="4">
				{#each full.bots as b (b.id)}
					{#if b.commands.length}
						<div>
							<Text size="xs" weight="semibold" class="mb-1 text-muted-foreground">Команды @{b.username}</Text>
							<ul class="space-y-1">
								{#each b.commands as c (c.command)}
									<li><button type="button" class="text-left text-sm hover:underline" onclick={() => (m.send('/' + c.command + (full.type === 'group' ? '@' + b.username : '')), onclose())}><span class="font-semibold text-primary">/{c.command}</span> — {c.description}</button></li>
								{/each}
							</ul>
						</div>
					{/if}
				{/each}
				{#if full.type === 'group'}
					<div>
						<Text size="xs" weight="semibold" class="mb-1 text-muted-foreground">Участники</Text>
						<ul class="divide-y divide-border">
							{#each full.members ?? [] as mem (mem.user.id)}
								<li class="flex items-center gap-2 py-2">
									<Avatar name={displayName(mem.user)} bot={mem.user.is_bot} size="sm" />
									<span class="min-w-0 flex-1">
										<Text tag="span" size="sm" class="block truncate">{displayName(mem.user)}</Text>
										<Text tag="span" size="xs" class="text-muted-foreground">@{mem.user.username}</Text>
									</span>
									<Badge size="sm" variant={mem.role === 'member' ? 'outline' : 'secondary'}>{roles[mem.role]}</Badge>
									{#if full.role === 'creator' && mem.role !== 'creator' && !mem.user.is_bot}
										<Button size="sm" variant="ghost" class="h-7 px-2 text-xs" onclick={() => run(() => api.setRole(full.id, mem.user.id, mem.role === 'administrator' ? 'member' : 'administrator'))}>
											{mem.role === 'administrator' ? 'снять админа' : 'в админы'}
										</Button>
									{/if}
									{#if admin && mem.role !== 'creator' && mem.user.id !== m.me?.id}
										<Button size="sm" variant="ghost" class="h-7 px-2 text-xs text-destructive" aria-label={`Удалить ${displayName(mem.user)}`} onclick={() => run(() => api.removeMember(full.id, mem.user.id))}>✕</Button>
									{/if}
								</li>
							{/each}
						</ul>
					</div>
					{#if admin}
						<div class="flex gap-2">
							<Input size="sm" list="cands" placeholder="username человека или бота" value={add} oninput={(e: Event) => (add = (e.currentTarget as HTMLInputElement).value)} />
							<datalist id="cands">{#each candidates as u (u.id)}<option value={u.username}>{displayName(u)}</option>{/each}</datalist>
							<Button size="sm" disabled={!add.trim()} onclick={() => run(async () => (await api.addMember(full.id, add.trim().replace(/^@/, '')), (add = '')))}>Добавить</Button>
						</div>
					{/if}
				{/if}
				{#if error}<Text size="sm" class="text-destructive">{error}</Text>{/if}
			</Stack>
		</CardContent>
		<CardFooter class="justify-between gap-2">
			{#if full.type === 'group' && full.role !== 'creator'}
				<Button variant="destructive" size="sm" onclick={() => run(async () => (await api.removeMember(full.id, m.me!.id), onclose()))}>Выйти из группы</Button>
			{:else}<span></span>{/if}
			<Button variant="outline" onclick={onclose}>Закрыть</Button>
		</CardFooter>
	</Card>
</div>
