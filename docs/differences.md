# Differences from laravel-php

The Vue components work against both packages unchanged, and tables written by the PHP package
stay valid. What differs:

## Answers

- Empty objects are answered as `{}`, as the contracts show. PHP answers `[]`.
- A remembered hit is refused when its link contains a backslash or a control character, or
  starts with `//`. Browsers would follow such a link off the site.

## Setup

- There is no `config/cape.php`. Limits and table names are fields of the value they belong to.
- Saved views and preferences name a table instead of a model.
- Traits, interfaces and base classes became values: `ViewProfiles` and `Preferences` instead of
  `HandlesViewProfiles` and `HandlesPreferences`; the fields `Leads`, `Tips` and `Models` instead
  of `LeadsForQuery`, `ProvidesSearchTips` and `ScoutSource`.
- `Label` and tip descriptions are given untranslated and translated by the package.
- Heroicons are part of the package and sent only with `Icons: heroicons.Set`. PHP sends them
  as soon as `blade-ui-kit/blade-heroicons` is installed.
- Users need a numeric ID.

## Mail

- The blocks live in the package `mailblocks`. They return the same HTML as the PHP classes.
- `template.HTML` marks HTML of your own, where PHP takes an `HtmlString`.
- An unknown variant is drawn as `Neutral`.

## Additions

- `Listing`, `Paginate` and `All` answer the rows of a table. In PHP the application writes them.
