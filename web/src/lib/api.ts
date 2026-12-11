// Client API (contracts/openapi.yaml). Same-origin fetches with the session cookie; errors become ApiError.

export type User = { id: number; username: string; first_name: string; last_name?: string; is_bot: boolean };
export type BotCommand = { command: string; description: string };
export type Bot = User & { commands: BotCommand[] };
export type Member = { user: User; role: 'creator' | 'administrator' | 'member' };
export type Entity = { type: string; offset: number; length: number; url?: string };
export type InlineButton = {
	text: string;
	callback_data?: string;
	url?: string;
	switch_inline_query?: string;
	switch_inline_query_current_chat?: string;
	copy_text?: { text: string };
};
export type ReplyKeyboard = {
	keyboard: { text: string }[][];
	is_persistent?: boolean;
	resize_keyboard?: boolean;
	one_time_keyboard?: boolean;
	input_field_placeholder?: string;
};
export type Message = {
	message_id: number;
	from?: User;
	chat: { id: number; type: string; title?: string };
	date: number;
	edit_date?: number;
	text?: string;
	entities?: Entity[];
	reply_to_message?: Message;
	via_bot?: User;
	reply_markup?: { inline_keyboard: InlineButton[][] };
	new_chat_members?: User[];
	left_chat_member?: User;
	group_chat_created?: boolean;
	new_chat_title?: string;
};
export type Chat = {
	id: number;
	type: 'private' | 'group';
	title: string;
	peer?: User;
	role: Member['role'];
	members_count: number;
	last_message?: Message;
	reply_keyboard?: ReplyKeyboard | null;
	bots: Bot[];
	members?: Member[];
};
export type CallbackAnswer = { answered: boolean; text?: string; show_alert?: boolean; url?: string };
export type InlineResult = {
	type: string;
	id: string;
	title?: string;
	description?: string;
	input_message_content?: { message_text: string };
};
export type InlineResults = { query_id: string; bot: User; answered: boolean; results: InlineResult[] };

export class ApiError extends Error {
	constructor(
		public status: number,
		public code: string,
		message: string
	) {
		super(message);
	}
}

async function call<T>(method: string, path: string, body?: unknown): Promise<T> {
	const res = await fetch(path, {
		method,
		credentials: 'same-origin',
		headers: body === undefined ? {} : { 'Content-Type': 'application/json' },
		body: body === undefined ? undefined : JSON.stringify(body)
	});
	if (res.status === 204) return undefined as T;
	const data = await res.json().catch(() => ({}));
	if (!res.ok) throw new ApiError(res.status, data.error ?? 'error', data.message ?? res.statusText);
	return data as T;
}

export const api = {
	authMe: () => call<{ authenticated: boolean; user_id: number }>('GET', '/api/v1/auth/me'),
	logout: () => call<void>('POST', '/auth/logout'),
	me: () => call<User>('GET', '/api/v1/me'),
	users: () => call<{ users: User[] }>('GET', '/api/v1/users').then((r) => r.users),
	createUser: (username: string, first_name: string) => call<User>('POST', '/api/v1/users', { username, first_name }),
	chats: () => call<{ chats: Chat[] }>('GET', '/api/v1/chats').then((r) => r.chats),
	chat: (id: number) => call<Chat>('GET', `/api/v1/chats/${id}`),
	openPrivate: (username: string) => call<Chat>('POST', '/api/v1/chats/private', { username }),
	createGroup: (title: string, members: string[]) => call<Chat>('POST', '/api/v1/chats/group', { title, members }),
	addMember: (chat: number, username: string) => call<Chat>('POST', `/api/v1/chats/${chat}/members`, { username }),
	setRole: (chat: number, user: number, role: string) => call<void>('PUT', `/api/v1/chats/${chat}/members/${user}`, { role }),
	removeMember: (chat: number, user: number) => call<void>('DELETE', `/api/v1/chats/${chat}/members/${user}`),
	history: (chat: number, before = 0) =>
		call<{ messages: Message[] }>('GET', `/api/v1/chats/${chat}/messages?limit=100${before ? `&before=${before}` : ''}`).then((r) => r.messages),
	send: (chat: number, text: string, reply_to = 0) => call<Message>('POST', `/api/v1/chats/${chat}/messages`, { text, reply_to }),
	edit: (chat: number, id: number, text: string) => call<Message>('PATCH', `/api/v1/chats/${chat}/messages/${id}`, { text }),
	remove: (chat: number, id: number) => call<void>('DELETE', `/api/v1/chats/${chat}/messages/${id}`),
	press: (chat: number, id: number, data: string) => call<CallbackAnswer>('POST', `/api/v1/chats/${chat}/messages/${id}/callback`, { data }),
	inline: (chat_id: number, bot: string, query: string) => call<InlineResults>('POST', '/api/v1/inline', { chat_id, bot, query }),
	choose: (chat_id: number, query: string, result_id: string) =>
		call<Message>('POST', `/api/v1/inline/${encodeURIComponent(query)}/choose`, { chat_id, result_id })
};
