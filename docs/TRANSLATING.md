# Translating broom

broom speaks a language when it has a catalog for it: one file,
`internal/i18n/catalog/<tag>.toml`. English (`en.toml`) is the source:
every key exists there, and whatever a catalog lacks is said in English.
Adding a language is adding its file, and nothing else; the settings
offer it as soon as it is there.

The languages broom is meant to speak, and the tag of each file:

| Tag | Language | Tag | Language | Tag | Language |
|---|---|---|---|---|---|
| `en` | English | `ja` | Japanese | `pl` | Polish |
| `zh-Hans` | Chinese, Simplified | `vi` | Vietnamese | `uk` | Ukrainian |
| `es` | Spanish | `tr` | Turkish | `th` | Thai |
| `hi` | Hindi | `ko` | Korean | `nl` | Dutch |
| `pt-BR` | Portuguese (Brazil) | `fr` | French | `ro` | Romanian |
| `bn` | Bengali | `de` | German | `cs` | Czech |
| `ru` | Russian | `id` | Indonesian | `sv` | Swedish |
| `it` | Italian | `zh-Hant` | Chinese, Traditional | `el` | Greek |
| | | | | `hu` | Hungarian |

`zh_TW`, `zh_HK` and `zh-Hant` find `zh-Hant`, every other Chinese
`zh-Hans`; every Portuguese finds `pt-BR`. No language of the list is
written right to left.

## Start

1. Copy `ru.toml` (it is complete) or `en.toml` to `<tag>.toml`, and
   translate every value. Keep the keys, the tables and the order.
2. Give the language its own name: `[language] name = "Deutsch"`. The
   settings list every language in its own name.
3. Add the tag to `complete` in `internal/i18n/catalog_test.go` once
   every key is translated: from then on the tests keep it complete.
4. Run the tests and look at the screens (see [Checking the
   layout](#checking-the-layout)).

```sh
go test ./internal/i18n/              # the catalogs
go test ./...                         # everything
broom --lang de                       # the interface in your language
BROOM_LANG=de broom scan              # the command line
```

## The format

```toml
[flow]
# A comment says where a text appears, or what a placeholder is.
nothing_to_clean = "Nothing to clean"
found_so_far.one = "Found {count} item, {size} so far"
found_so_far.other = "Found {count} items, {size} so far"
```

- A key is the table and the name: `flow.nothing_to_clean`. Tables are
  the parts of broom: `keys` (the key hints), `home` (the main screen),
  `shell` (the frame around every screen), `flow` (scan, review,
  confirm, clean, summary of every module), `settings`, `cli` (what the
  command line prints), `engine` (why an entry was left alone), one
  table per module (`large`, `dupes`, `uninstall`, `startup`,
  `diskusage`, `undo`), and `data` (see [Data](#data)).
- `{name}` is a placeholder: a number, a size, a path, another text. Keep
  every placeholder of the English text, and nothing else; move it where
  your language puts it. A number in a placeholder is written the way
  your language writes numbers (`1 234` in Russian), a size with your
  units (`size.*`).
- A text with plural forms is a table of forms. Give exactly the forms
  your language has (CLDR, see below), no more and no fewer. `{count}` is
  the number the form is chosen by. A form for exactly one may say "one"
  in words and leave `{count}` out.
- `\n` is a line break, kept where the English has one (command line
  help, a few long messages).
- Quotes: `format.quote` is how a name is quoted in a sentence; use the
  quotation marks of your language (`«»`, `„“`, `「」`).

### Plural forms

broom chooses the form by the rules of the Unicode CLDR
(`golang.org/x/text/feature/plural`). The test
`TestEveryPluralTextHasTheFormsItsLanguageNeeds` says which forms are
missing or too many. The forms of the languages of the list:

| Forms | Languages |
|---|---|
| `other` | `zh-Hans`, `zh-Hant`, `ja`, `ko`, `vi`, `th`, `id` |
| `one`, `other` | `en`, `es`, `fr`, `it`, `de`, `nl`, `sv`, `el`, `hu`, `tr`, `hi`, `bn`, `pt-BR` |
| `one`, `few`, `other` | `ro` |
| `one`, `few`, `many`, `other` | `ru`, `uk`, `pl`, `cs` |

(Newer CLDR gives Spanish, French and Italian a `many` form for numbers
like 1 000 000 written in compact form; broom never writes them so, and
the rules it uses do not ask for it.)

When in doubt, the test is right: it asks CLDR. In Russian, `one` is 1,
21, 31...; `few` 2-4, 22-24...; `many` 0, 5-20, 25-30...; `other` is
for fractions (1,5), which broom never counts, but CLDR asks for it.

A plural text is often a whole sentence, because the words around the
number change with it ("1 item was", "3 items were"). Translate the
whole sentence in every form; do not try to build it from pieces.

### Data

The keys under `data.` are texts the code holds in English because they
are data as well: the titles and descriptions of rules, the notes of
findings, the reasons of errors, the help of the commands. JSON output
and the removal log keep them in English; what a person sees is
translated by finding the English text among these keys. So:

- the key of a `data.` text means nothing; what matters is the English
  value, and the English value must stay exactly what the code says;
- `{name}` in a `data.` text stands for any text: `"Leftovers of {app}"`
  is found for "Leftovers of Xcode", and `{app}` is translated again if
  it is itself a text of the catalog;
- a text the code puts together from sentences is translated sentence by
  sentence, and a list joined with commas item by item, so translate
  each sentence and each item as it stands alone.

## Length limits

Every screen must work in a terminal of 80 by 24. Text wraps or is cut
where it must, and columns take the width of their widest label, so a
longer word does not break the screen; but a word that is cut is a word
nobody reads. Keep these short (cells as the terminal counts them: a
Chinese, Japanese or Korean character is two cells, a letter with its
accents one):

| Keys | At most |
|---|---|
| `keys.*` (the key hints of the footer) | about 16 cells; the footer of 80 columns shows five or six |
| `shell.fact_*` (the labels of the masthead) | 10 |
| `data.badge.*`, `uninstall.status_*` (badges in capitals, at the right margin of a row) | 16 |
| `flow.answer_*`, `dupes.answer_move`, `undo.answer_restore`, `startup.answer_run`, `settings.answer_*` (buttons, in capitals) | 18 |
| `flow.to_trash`, `flow.in_use`, `undo.new_name` (marks before a path) | 10 |
| `cli.outcome.*`, `cli.clean.*` words of the first column | 13 |
| `cli.undo.not_restorable` ... (the first column of undo) | 15 |
| `large.short_*` (the kind column) | 7 (the column takes the width of its widest label, so a four-character Japanese word of 8 cells is fine) |
| `large.short_years` ... (the age column) | 5 |
| `uninstall.col_*` (column heads) | Version 10, Size 8, Last used 10 |
| `dupes.role_extra`, `data.badge.stays` | 8 |

The comments in `en.toml` repeat the limit where there is one.

Capitals: headings, badges, buttons and everything in the top row of the masthead are
put in capitals by broom, the way your language does (`Theme.Upper`,
golang.org/x/text/cases): Turkish `i` becomes `İ`, Greek drops its
accents, and Chinese, Japanese, Korean, Thai, Hindi and Bengali stay as
they are. Write them in ordinary case.

## Checking the layout

```sh
go test ./internal/screens -update -lang de            # the screens whose layout depends on the words, into docs/screens/de/
go test ./internal/screens -update -lang de -full      # every screen
go test ./internal/screens -update -lang de -screen settings   # only the screens whose name has "settings"
go test ./internal/screens -lang de                    # compare with what is committed
```

The test builds a sandbox (a fixture home, nothing of yours is touched),
drives broom through the screens in the process, without a terminal,
and saves each as text: a language takes about ten seconds. Read them: a
word cut short, a column pushed out of line, a sentence that runs off the
screen. English goes to `docs/screens`, every other language to
`docs/screens/<tag>`. Commit them with the translation: from then on the
tests compare every screen of the language with its file, and fail on any
difference, so that a change of layout or of a word shows in the pull
request that makes it. (A screen is drawn at 80 by 24, and at other
sizes where the layout calls for it; the sandbox is always the same, and
so is the clock, so a capture is the same on every Mac.)

`scripts/screens.sh --lang de` does the same in a real terminal (tmux),
about eleven seconds a screen. It is needed only for the ten screens that
are caught half way or mount a disk image (`scripts/screens.sh --lang de
--terminal`); see [ARCHITECTURE.md](ARCHITECTURE.md#the-captures-of-the-screens).

Two pseudo-languages exist for this check and for nothing else; they are
not offered in the settings:

- `en-XA`: English with accented letters, every word about 40 per cent
  longer (German and Finnish are that much longer than English);
- `en-XW`: English in full-width letters, every letter two cells wide, as
  Chinese, Japanese and Korean are.

```sh
broom --lang en-XA
go test ./internal/screens -update -lang en-XW -full   # to look at; delete docs/screens/en-XW after
```

The tests render the main views in Russian and in both pseudo-languages
at several sizes and check that every line fills the screen exactly
(`TestTheFlowKeepsItsShapeInEveryLanguage`,
`TestTheScreenKeepsItsShapeInEveryLanguage`).

## Words of macOS

Use the words macOS uses in your language, exactly as its menus and
System Settings write them: a reader recognizes them, and finds the
place broom points at. Look them up on a Mac switched to your language,
or in Apple's glossaries (applelocalization.com).

Every Mac carries them. The names of the System Settings panes are in
`/System/Library/ExtensionKit/Extensions/*.appex/Contents/Resources/`
(`InfoPlist.loctable` for a name, `Localizable.loctable` for the texts
in it: Login Items is `LoginItems.appex`), the words of Finder in
`/System/Library/CoreServices/Finder.app/Contents/Resources/<lang>.lproj/`
(`LocalizableMerged.strings`; the "Locked" checkbox of Get Info is
`InfoWindowGeneralView.strings`). Read them without changing anything:

```sh
plutil -convert json -o - \
  /System/Library/ExtensionKit/Extensions/LoginItems.appex/Contents/Resources/Localizable.loctable
```

They may change with the version of macOS, so check the latest macOS you
can, and take what you find there over what you remember. macOS has no
Bengali: `bn` can only be checked against the other Indian languages and
common usage.

| English | Russian, as macOS writes it | Note |
|---|---|---|
| Trash | Корзина | Always capitalized, like a name: "в Корзину", "из Корзины". |
| Applications (the folder) | Программы | |
| Downloads, Documents, Desktop | Загрузки, Документы, Рабочий стол | |
| Library (the folder) | Библиотеки | Paths stay as they are: `~/Library/Caches`. |
| Finder | Finder | Never translated in Russian (only Simplified Chinese macOS calls it 访达). |
| Get Info, Locked | Свойства, Защита | The window and the checkbox of Finder. |
| Put Back | Восстановить | The command of Finder for an item in the Trash. |
| System Settings | Системные настройки | |
| General | Основные | |
| Login Items & Extensions | Объекты входа и расширения | |
| Privacy & Security | Конфиденциальность и безопасность | |
| Full Disk Access | Доступ к диску | |
| Accessibility | Универсальный доступ | |
| Reduce motion | Уменьшить движение | |
| Language & Region | Язык и регион | |
| login item | объект входа | |
| background item | фоновый объект | |
| launch agent, launch daemon | агент запуска, демон запуска | |
| application | программа | macOS says "программа", not "приложение". |
| bundle identifier | идентификатор пакета | |
| property list | файл plist | |
| Spotlight, iCloud, App Store, Xcode | the same | Names are never translated. |
| volume | том | |
| hard link, symbolic link | жёсткая ссылка, символическая ссылка | |

## Glossary of broom

| English | Russian | Note |
|---|---|---|
| broom | broom | The name, always in lower case, never translated or declined. |
| scan | проверка | What broom does before it shows anything; it changes nothing. |
| clean | очистить, очистка | To remove what was selected: to the Trash or for good. |
| rule | правило | One kind of thing broom can remove (Chrome cache). |
| module | модуль | One part of the main screen (Junk cleanup, Disk usage). |
| entry, item | объект | One file or folder a scan found. |
| finding | (not shown) | |
| selected | выбрано | Checked in a list. |
| safe / caution | безопасно / осторожно | The risk of a rule: safe rules are preselected, caution ones never. |
| in use | занято | Data of an application that is running. |
| removed permanently | удаляется навсегда | Only what regenerates (caches, logs). |
| moved to the Trash | в Корзину | What you made always goes there; `broom undo` brings it back. |
| exclusion | исключение | A path broom never scans and never removes. |
| configuration, settings | настройки | One word for both in Russian. |
| removal log | журнал удалений | `~/Library/Logs/broom/removals.jsonl`. |
| run | запуск | One clean, as the log records it. |
| restore, undo | вернуть, отмена | Put back from the Trash. |
| duplicate, extra copy | дубликат, лишняя копия | One copy of each set always stays. |
| sandbox | песочница | A fixture home for trying broom out. |
| dry run | пробный прогон | `--dry-run`: lists, changes nothing. |
| motion | анимация | The setting that turns animation on and off. |

## Style

- Write as broom writes in English: short, plain, exact. Say what
  happens and what it costs; no exclamation marks, no "please".
- The interface speaks to the user (in Russian: "вы", lower case, and
  the imperative: "Нажмите", "Выберите").
- Keep the names of keys, commands, flags, paths and file formats as
  they are: `enter`, `esc`, `broom undo`, `--path`, `~/Library`, `plist`.
- `[y/N]` stays: the command line takes `y`, `yes`, and the words of
  `cli.yes_answers` (Russian adds `д` and `да`).
- What is for programs stays English in every language: `--json`, the
  removal log, the configuration file, the names of commands and flags.
