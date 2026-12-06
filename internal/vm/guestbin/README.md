# Guest agent

`make build` compiles `cmd/orchestra-guest` for Linux into `arm64/` and `amd64/`, and the
app embeds the one that matches its own architecture in the bot's computer: each slice of
the universal macOS app carries only its own. Builds without it report that the agent is
missing.
