# Vendored UI8Kit registry tree

`{kit,compose,utils,icons,styles}` is copied as is from [buildytech/chat](https://github.com/buildytech/chat)
`registry/svelte/src` at commit `437dda1` (the same tree smartycab vendors; Apache-2.0). Files carry their own
"Code generated … DO NOT EDIT" headers: do not edit them here; refresh with `scripts/vendor-ui8kit.sh /path/to/chat`
in its own commit.

Rules: [ui8kit/contract](https://github.com/ui8kit/contract) @ `a929cbca4099944001e4153e3fb5801fef496566`.
Screens compose these components; colours, radius and spacing come only from the kit tokens (theme.css).
