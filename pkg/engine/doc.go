// Package engine runs bot logic over Bot API updates.
//
// A Handler receives a Context and queues replies as botapi.Method values
// (c.Reply, c.AnswerCallback, c.EditMessage, c.Do). Bot.Handle returns the
// queued methods; the transport (pkg/runtime with pkg/local or pkg/telegram)
// sends them. Router dispatches commands, callback prefixes, text, regexes and
// inline queries to handlers, identically on every transport.
package engine
