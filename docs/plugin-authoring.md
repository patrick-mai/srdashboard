# Plugin authoring

## Terminology

| Layer | Role |
|-------|------|
| **Display** | SRDashboard itself — live ranges, targets, footer stats |
| **Plugin** | Loaded from `plugins/{id}/` (selector on master) |
| **Logic** | Server scoring: builtin Go under `host/games/{pkg}/`, or optional `logic.wasm` for third-party plugins |
| **View** | Browser UI in `view.js` → `SRPluginViews[id]` |

## Directory layout

Every plugin is **one folder** under `plugins/`:

```
plugins/
  classic-range/
    manifest.xml          ← identity + shipped default config
    config.xml            ← optional site overrides (gitignored, not shipped)
    view.js
    theme.css             (optional; display plugins may rely on static/style.css)
    target-registry.js    (ISSF / custom Scheibe geometry; each plugin ships its own copy)
    config-schema.json    (display plugins only — games expose schema from Go ConfigSchema())
    rulebook.json         (kind="game" only — Regeln overlay)
    assets/               (target SVGs and game art; keep per plugin)
```

Host code lives under `host/` (`loader/`, `rangestate/`, `logicapi/`, `games/`).  
Builtin game packages register via `loader.RegisterBuiltin` (blank-import `host/games/all` from the server).  
Shipped plugins go out as folders in each release tree (`dist/<platform>/plugins/{id}/`). Extra / third-party plugins are added the same way: place a folder under `plugins/{id}/` and reload (or restart) the host.

Plugins are **self-contained**: graphics and game UI used by more than one plugin stay duplicated in each folder (no shared `plugins/_shared/`).

## manifest.xml

Required attributes on `<plugin>`: `id`, `label`, `version`. Optional: `minHostVersion`, `mode`, `kind`.

```xml
<?xml version="1.0" encoding="UTF-8"?>
<plugin id="classic-range" label="Classic Range View" version="1.0.0" mode="per-range" kind="display">
  <description>Standard target, footer stats, and last-10 chart — the default range display.</description>
  <entrypoints view="view.js"/>
  <assetsDir>assets</assetsDir>
</plugin>
```

### Logic entrypoints

- **Builtin games:** `entrypoints logic="builtin"` — scoring lives in `host/games/{pkg}/` and is compiled into the host.
- **Third-party WASM:** ship `logic.wasm` (or set `entrypoints logic="logic.wasm"`). The host loads it with wazero (`host/loader.WasmLogic`). Expected exports: `init`, `on_shot`, `view_model` (JSON in/out via `alloc` + ptr/len).
- **Display plugins:** no scoring logic; omit `logic` or leave empty.

## config-schema.json vs Go ConfigSchema()

- **Display plugins** (`kind="display"`): the host reads `plugins/{id}/config-schema.json` when present.
- **Builtin games** (`kind="game"`, `logic="builtin"`): schema comes from Go `Logic.ConfigSchema()`. Do not rely on a JSON file in the plugin folder for games.

## rulebook.json

Games may ship `rulebook.json` (title + sections). The master **Regeln** button loads it via `static/rulebook.js` (`window.SRRulebook`). Display plugins must not ship a rulebook.

## config.xml (same folder)

Site-specific overrides, merged on top of manifest defaults:

```xml
<?xml version="1.0" encoding="UTF-8"?>
<pluginConfig id="classic-range">
  <!-- plugin-specific keys -->
</pluginConfig>
```

## view.js contract

Register on `SRPluginViews` (IIFE recommended so classic scripts can reload safely):

```javascript
window.SRPluginViews = window.SRPluginViews || {};
window.SRPluginViews.myplugin = function render(container, viewModel, assetsBaseUrl) {
  // Draw UI from server viewModel only
};
```

Host helpers available on the Masterdisplay/shooter routes: `window.SRCore`, `window.SRAudio`, `window.SRPluginShell`, `window.SRAuth`.

## Extra plugin zip (optional)

Shipped plugins are not zipped. For a plugin that is not part of the default set, you can pack a single folder:

```bash
go run ./cmd/zip-plugin plugins/my-extra-plugin
```

That writes `{id}-{version}.srplugin.zip` (excludes `config.xml` and Go logic sources). Drop the unpacked folder under `plugins/`, or install the zip through the host loader.

## Load / activate

- Shipped and custom plugins live as folders under `plugins/{id}/`
- Startup and `POST /api/plugins/reload` rescan that directory (dynamic load; no web upload)
- Activate via the master selector or `POST /api/plugins/activate` with `{"id":"…"}`

## Runtime URLs

- Assets: `/plugins/{id}/view.js`, `/plugins/{id}/assets/…`
- API: `GET /api/plugins/active`, `GET /api/plugins/session`, `POST /api/plugins/control`
