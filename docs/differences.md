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

## File manager

Setup:

- It is a package of the application: `filemanager.New(...)` in `Packages`, the tables in `Migrations`.
- Abilities became functions: `Access`, `Transfer`, `Visible` and `Writable` instead of `ability`,
  `transfer_ability` and `write_ability`.
- `People` replaces the user model and the avatar attribute.
- `TrashDays: 0` keeps the trash until it is emptied, where PHP takes `null`.
- A missing salt, a missing disk or a `Root` that leaves its disk stops the application from starting.
- Endpoints are found by their route names, `filemanager.*`, instead of by their controller.
- Uploads are limited by `MaxUploadKilobytes` and `MaxRequestKilobytes` instead of `php.ini`.

Files and names:

- New thumbnails are JPEG, or PNG when the picture is transparent. The WebP thumbnails of PHP stay
  in use.
- WebP, BMP, TIFF and HEIC pictures get no thumbnail and no details.
- `.`, `..` and names with control characters are refused, on `Direct` drives also names that
  start with a dot.
- Files open in a sandbox without scripts, except PDFs.
- Several files moved from a `Direct` drive to another one each keep their own content, and two
  drives may share a disk.
- The original of a moved or deleted file is removed only after the database has saved the change.
- A ZIP is sent while it is packed, without a temporary file.
- `%` and `_` in a search are ordinary characters.
- On cloud storage, a file renamed outside is recognised by its size and time only, so it usually
  counts as a new file.
- An outdated link to the page opens the closest place that exists, where PHP answers with an error.

## Additions

- `Listing`, `Paginate` and `All` answer the rows of a table. In PHP the application writes them.
