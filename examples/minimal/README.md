# minimal

Runs one update through an `engine.Bot` in-process — no network, no Telegram,
no hub — and prints the Bot API methods the bot returns as JSON.

```bash
go run ./examples/minimal
# sendMessage {"chat_id":1,"text":"Echo: hello","reply_markup":{...}}
```

Use this shape for unit tests of bot logic.
