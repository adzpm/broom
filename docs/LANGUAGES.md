# Languages

broom speaks 25 languages. Every one is written in its own name in the
settings, and has the tag you give to `--lang`:

| Tag | Language | Tag | Language | Tag | Language |
|---|---|---|---|---|---|
| `en` | English | `ja` | 日本語 | `pl` | Polski |
| `zh-Hans` | 简体中文 | `vi` | Tiếng Việt | `uk` | Українська |
| `es` | Español | `tr` | Türkçe | `th` | ไทย |
| `hi` | हिन्दी | `ko` | 한국어 | `nl` | Nederlands |
| `pt-BR` | Português (Brasil) | `fr` | Français | `ro` | Română |
| `bn` | বাংলা | `de` | Deutsch | `cs` | Čeština |
| `ru` | Русский | `id` | Bahasa Indonesia | `sv` | Svenska |
| `it` | Italiano | `zh-Hant` | 繁體中文 | `el` | Ελληνικά |
| | | | | `hu` | Magyar |

The interface, what the command line prints, and the reasons an entry is
left alone are translated, with the words macOS uses in that language for
what it names (the Trash, Finder, System Settings and its panes). What is
for programs stays English in every language: `--json`, the names of
commands and flags, the removal log, the configuration file. A text a
language does not have yet is shown in English. Numbers, sizes and dates
are written the way the language writes them (`1,5 ГБ`).

## Which language broom speaks

The language is the first of these that names a language broom has:

1. `--lang` (`broom --lang de scan`) or the environment variable
   `BROOM_LANG`: for this run only;
2. the setting *Language*, if it is not Automatic;
3. `LC_ALL`, `LC_MESSAGES`, `LANG` (`de_DE.UTF-8`);
4. the languages of macOS, preferred first (System Settings > General >
   Language & Region);
5. English.

A language broom has no catalog for is passed over, and the next source
decides: a Mac set to Danish and then German speaks German. `C` and
`POSIX` name no language. A locale is read the way it is usually
written: `ru_RU.UTF-8`, `pt-PT` and `pt_BR` are all Portuguese (Brazil),
`zh_TW`, `zh-HK` and `zh-Hant` find Traditional Chinese, every other
Chinese Simplified.

## Choosing a language

- In the interface: press `s` on the main screen, and choose *Language*:
  Automatic (it shows which language the system would pick) or one of the
  languages above. The choice is saved at once and applies at once.
- On the command line: `broom config set language de` saves it, `broom
  config set language auto` goes back to Automatic. `--lang` and
  `BROOM_LANG` win over the setting for one run.

```sh
broom --lang ja                  # the interface in Japanese, this once
BROOM_LANG=pt-BR broom scan      # the command line in Portuguese
broom config set language ru     # for good
```

To correct a text or add a language, read
[TRANSLATING.md](TRANSLATING.md).
