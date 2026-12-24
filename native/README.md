# native

Built-in backend resources embedded into the binary with Go `embed`.

Current contents:

- `400.html` ... `504.html`: default HTTP error pages.
- `error.css`: shared stylesheet for the built-in error pages, served at
  `/__openlua/error.css`.

Lookup order in `lua_web`:

1. `<WebApp.GetServerPath()>/<code>.html` on disk (allows deployment overrides);
2. embedded `native/<code>.html`;
3. plain-text fallback.

Add new resources here and expose them from `assets.go`; updating them requires
rebuilding the binary.
