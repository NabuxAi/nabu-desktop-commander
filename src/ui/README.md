# Shared look of the web pages

These three files are the source of the blocks that every page carries inside itself. A page
stays one self-contained file: no font, script, picture or style is loaded from anywhere.

| Source | Marker pair in a page | Used by |
|---|---|---|
| `nabu-theme.css` | `/*<nabu-theme v1>*/` ... `/*</nabu-theme>*/` inside `<style>` | all pages |
| `nabu-ui.js` | `/*<nabu-ui v1>*/` ... `/*</nabu-ui>*/` inside `<script data-nabu="ui">` | landing, dashboard |
| `nabu-early.js` | `/*<nabu-early v1>*/` ... `/*</nabu-early>*/` inside `<script data-nabu="early">` in `<head>` | landing, dashboard |

The trust pages (`src/trust/*.html`) take the style only. Their content security policy allows no script.

## Changing something

1. Edit the file here, never the copy in a page.
2. From the repository root run `go run scripts/sync-ui.go`. With `-check` it only reports.
3. Commit the source and the pages together. `TestSharedUIBlocksIdentical` fails when they differ,
   `TestSharedBlockBudget` when a block grows past its size limit.

To put a block into another page, add its empty marker pair and run the tool.

## Style

Everything lives in cascade layers (`nc.tokens`, `nc.base`, `nc.comp`, `nc.util`), so the page's own
CSS, which is in no layer, always wins. Names start with `nc-`. Dark glass is the default;
`<html data-theme="light">` turns the same tokens light. Bare elements (buttons, inputs, headings,
`code`, `dialog`) are styled without a class. A bare `<button>` is the soft button, `button.primary` the white one.

Glass is a gradient of white alpha with a masked one-pixel rim. Only `.nc-bar` blurs what is behind it,
because blur is what makes a page slow. `--nc-text-4` is for decoration only: it is too faint to read.

## Script

`window.NabuUI`, also there (as a stub that does nothing) when the block fails:

- `start({fa, en})` picks the language: `?lang=`, then the stored choice, then the browser.
- `setLang('fa' | 'en')`, `lang`, `onLang(fn)`
- `t(key, english, {name: value})`, `num(n)`, `date(d)`, `dur(seconds)`
- `light(el)` lets a surface follow the pointer.
- `bg.start()`, `bg.stop()`, `bg.set('idle' | 'busy' | 'alert')` drive the moving background. It does not
  start with reduced motion, reduced transparency, data saver, the light theme or a weak machine, and it
  removes itself when frames get slow. After changing the theme call `bg.start()` again: it checks anew.

Markup is written in English. `data-i18n="key"` marks the text of a node, `data-i18n-attr="aria-label:key"`
an attribute, and the page keeps the Persian strings between `/*<nabu-i18n-fa>*/` and `/*</nabu-i18n-fa>*/`.
Do not put `data-i18n` on a node whose text a script writes.
