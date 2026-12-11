// The messenger state: chats, messages per chat, the live event stream. One instance for the app.
import { api, type Chat, type Message, type User } from './api';

export type Toast = { id: number; text: string; alert: boolean };

export class Messenger {
	me = $state.raw<User | null>(null);
	chats = $state.raw<Chat[]>([]);
	current = $state<number | null>(null);
	messages = $state.raw<Record<number, Message[]>>({});
	typing = $state.raw<Record<number, string>>({});
	toasts = $state.raw<Toast[]>([]);
	online = $state(false);
	#source: EventSource | null = null;
	#toastId = 0;

	chat = $derived.by(() => this.chats.find((c) => c.id === this.current) ?? null);

	async start() {
		this.me = await api.me();
		await this.refreshChats();
		this.connect();
	}

	stop() {
		this.#source?.close();
	}

	async refreshChats() {
		this.chats = await api.chats();
	}

	connect() {
		this.#source?.close();
		const es = new EventSource('/api/v1/events', { withCredentials: true });
		this.#source = es;
		es.addEventListener('ready', () => (this.online = true));
		es.onerror = () => (this.online = false);
		es.addEventListener('message', (e) => this.#onMessage(JSON.parse(e.data)));
		es.addEventListener('message_edited', (e) => this.#onEdited(JSON.parse(e.data)));
		es.addEventListener('message_deleted', (e) => {
			const d = JSON.parse(e.data) as { chat_id: number; message_id: number };
			this.#setMessages(d.chat_id, (ms) => ms.filter((m) => m.message_id !== d.message_id));
		});
		es.addEventListener('chat_updated', (e) => this.#upsertChat(JSON.parse(e.data)));
		es.addEventListener('chat_removed', (e) => {
			const d = JSON.parse(e.data) as { chat_id: number };
			this.chats = this.chats.filter((c) => c.id !== d.chat_id);
			if (this.current === d.chat_id) this.current = null;
		});
		es.addEventListener('reply_keyboard', (e) => {
			const d = JSON.parse(e.data);
			this.chats = this.chats.map((c) => (c.id === d.chat_id ? { ...c, reply_keyboard: d.reply_keyboard } : c));
		});
		es.addEventListener('chat_action', (e) => {
			const d = JSON.parse(e.data) as { chat_id: number; user: User; action: string };
			this.typing = { ...this.typing, [d.chat_id]: d.user.first_name };
			setTimeout(() => {
				const { [d.chat_id]: _, ...rest } = this.typing;
				this.typing = rest;
			}, 5000);
		});
	}

	#setMessages(chatID: number, f: (ms: Message[]) => Message[]) {
		if (!this.messages[chatID]) return;
		this.messages = { ...this.messages, [chatID]: f(this.messages[chatID]) };
	}

	#onMessage(m: Message) {
		const id = m.chat.id;
		this.#setMessages(id, (ms) => (ms.some((x) => x.message_id === m.message_id) ? ms.map((x) => (x.message_id === m.message_id ? m : x)) : [...ms, m]));
		if (m.from && this.typing[id]) {
			const { [id]: _, ...rest } = this.typing;
			this.typing = rest;
		}
		const known = this.chats.find((c) => c.id === id);
		if (!known) {
			void this.refreshChats();
			return;
		}
		this.chats = [{ ...known, last_message: m }, ...this.chats.filter((c) => c.id !== id)];
	}

	#onEdited(m: Message) {
		this.#setMessages(m.chat.id, (ms) => ms.map((x) => (x.message_id === m.message_id ? m : x)));
		this.chats = this.chats.map((c) => (c.id === m.chat.id && c.last_message?.message_id === m.message_id ? { ...c, last_message: m } : c));
	}

	#upsertChat(c: Chat) {
		const old = this.chats.find((x) => x.id === c.id);
		const merged = old ? { ...old, ...c, last_message: c.last_message ?? old.last_message } : c;
		this.chats = old ? this.chats.map((x) => (x.id === c.id ? merged : x)) : [merged, ...this.chats];
	}

	async open(id: number) {
		this.current = id;
		const [full, history] = await Promise.all([api.chat(id), api.history(id)]);
		this.#upsertChat(full);
		this.messages = { ...this.messages, [id]: history };
	}

	async openPrivate(username: string) {
		const c = await api.openPrivate(username);
		this.#upsertChat(c);
		await this.open(c.id);
	}

	async createGroup(title: string, members: string[]) {
		const c = await api.createGroup(title, members);
		this.#upsertChat(c);
		await this.open(c.id);
	}

	async send(text: string, replyTo = 0) {
		if (this.current === null || !text.trim()) return;
		const m = await api.send(this.current, text, replyTo);
		this.#onMessage(m);
	}

	toast(text: string, alert = false) {
		const t = { id: ++this.#toastId, text, alert };
		this.toasts = [...this.toasts, t];
		if (!alert) setTimeout(() => this.dismiss(t.id), 3500);
	}

	dismiss(id: number) {
		this.toasts = this.toasts.filter((t) => t.id !== id);
	}
}

export function displayName(u?: User | null): string {
	if (!u) return '';
	return [u.first_name, u.last_name].filter(Boolean).join(' ') || u.username;
}

export function chatTitle(c: Chat): string {
	return c.type === 'private' && c.peer ? displayName(c.peer) : c.title;
}

export function initials(s: string): string {
	const parts = s.replace(/[^\p{L}\p{N} ]/gu, '').trim().split(/\s+/);
	return ((parts[0]?.[0] ?? '?') + (parts[1]?.[0] ?? '')).toUpperCase();
}

export function preview(m?: Message): string {
	if (!m) return '';
	if (m.text) return m.text.replace(/\s+/g, ' ');
	if (m.group_chat_created) return 'Группа создана';
	if (m.new_chat_members?.length) return `${m.new_chat_members.map(displayName).join(', ')} в группе`;
	if (m.left_chat_member) return `${displayName(m.left_chat_member)} вышел(а)`;
	return '';
}

export function time(unix: number): string {
	const d = new Date(unix * 1000);
	return d.toLocaleTimeString('ru-RU', { hour: '2-digit', minute: '2-digit' });
}
