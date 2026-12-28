# Changelog

## [1.2.1](https://github.com/episki/episki-cli/compare/v1.2.0...v1.2.1) (2026-12-28)


### Bug Fixes

* **deps:** build with go 1.26.12 ([#23](https://github.com/episki/episki-cli/issues/23)) ([8f7bf10](https://github.com/episki/episki-cli/commit/8f7bf1015d7956dc4cd06a6f38eda9b87aea1e22))
* **deps:** Bump the go group across 1 directory with 2 updates ([#20](https://github.com/episki/episki-cli/issues/20)) ([6b4a427](https://github.com/episki/episki-cli/commit/6b4a427016b0fc01f1933b366f3032ef49904f32))
* **deps:** update dbus to 5.2.4 and pflag to 1.0.10 ([#25](https://github.com/episki/episki-cli/issues/25)) ([cd4096a](https://github.com/episki/episki-cli/commit/cd4096a1c48cfbfac71ee83cbf79041e43bb799e))

## [1.2.0](https://github.com/episki/episki-cli/compare/v1.1.2...v1.2.0) (2026-11-29)


### Features

* **auth:** sign in through episki's consent page; explain withheld workspaces ([#16](https://github.com/episki/episki-cli/issues/16)) ([ee18efa](https://github.com/episki/episki-cli/commit/ee18efac7a6c023f87e7c8c0dbcfa3d42a78ac33))
* evidence verify and versioned uploads, work-item comments, recurring work ([#17](https://github.com/episki/episki-cli/issues/17)) ([95d2327](https://github.com/episki/episki-cli/commit/95d23270665dbbc633820c86bf0ce863e7501441))
* **terraform:** push Terraform state into the asset inventory ([#15](https://github.com/episki/episki-cli/issues/15)) ([3f99074](https://github.com/episki/episki-cli/commit/3f99074c609106fe4ce0b07df2e153a040a15243))


### Bug Fixes

* **resources:** follow core's picked-day columns (due_date, valid_through, ...) ([#14](https://github.com/episki/episki-cli/issues/14)) ([551fd82](https://github.com/episki/episki-cli/commit/551fd823f664dcc2691fff63d587335609dbf223))

## [1.1.2](https://github.com/episki/episki-cli/compare/v1.1.1...v1.1.2) (2026-11-17)


### Bug Fixes

* **deps:** bump Go toolchain to 1.26.11 for GO-2026-6859 ([#12](https://github.com/episki/episki-cli/issues/12)) ([dc9222a](https://github.com/episki/episki-cli/commit/dc9222a1940883ceba9c58284292947a9fdf3d9f))
* **deps:** Bump golang.org/x/term ([#11](https://github.com/episki/episki-cli/issues/11)) ([bc361ff](https://github.com/episki/episki-cli/commit/bc361ff82e3f4c2599c95f546803c6c0a6d49067))
* **deps:** Bump golang.org/x/term from 0.46.0 to 0.47.0 in the go group ([#8](https://github.com/episki/episki-cli/issues/8)) ([d1dbd29](https://github.com/episki/episki-cli/commit/d1dbd295940439163f1f8e759dde62e2b5c3b22e))

## [1.1.1](https://github.com/episki/episki-cli/compare/v1.1.0...v1.1.1) (2026-10-22)


### Bug Fixes

* **deps:** Bump golang.org/x/term from 0.45.0 to 0.46.0 in the go group ([#7](https://github.com/episki/episki-cli/issues/7)) ([0484f4e](https://github.com/episki/episki-cli/commit/0484f4e84280a77bb84da603748744f1244fe52e))
* **deps:** Bump the actions group with 4 updates ([#4](https://github.com/episki/episki-cli/issues/4)) ([bfc3b3c](https://github.com/episki/episki-cli/commit/bfc3b3c8edc26f2099f57a196daf3c60ba553607))

## [1.1.0](https://github.com/episki/episki-cli/compare/v1.0.0...v1.1.0) (2026-08-27)


### Features

* **evidence:** upload a file as evidence from the terminal ([9fbf049](https://github.com/episki/episki-cli/commit/9fbf0492c38e2c76b68875b8301ca8ba103b5d0f))
* **resources:** vendors, programs, obligations, exceptions, and goals ([eb22aa6](https://github.com/episki/episki-cli/commit/eb22aa69d28e8e61ff0cb084a603f233d656f04d))


### Bug Fixes

* **auth:** sign in with the emailed code, not the emailed link ([37d0bc9](https://github.com/episki/episki-cli/commit/37d0bc91922b3cc5c75ff0f61858b714a5f94773))
* **resources:** restore --archived, and stop leaking PGRST116 at users ([089f47c](https://github.com/episki/episki-cli/commit/089f47c9cc4c60c4e5728eddb24a94254c601a10))


### Miscellaneous Chores

* release 1.1.0 ([c594e03](https://github.com/episki/episki-cli/commit/c594e03cf6e4c6f393d68fae75f8a1b02df88d84))

## 1.0.0 (2026-07-05)


### Features

* **auth:** auth refresh command and workspace-claim decoding ([83d30cc](https://github.com/episki/episki-cli/commit/83d30ccb00e70cafefb78895c43dce6b6a4f3d16))
* **auth:** branded sign-in pages for the loopback flow ([fea6e45](https://github.com/episki/episki-cli/commit/fea6e454b3956b58a581a7db996325c78c940e1c))
* **auth:** magic-link email login; loopback redirect without path ([263ecaf](https://github.com/episki/episki-cli/commit/263ecaff3ff2f5f602724e424ce298fbd5a320af))
* **config:** default to the production episki project ([1e92161](https://github.com/episki/episki-cli/commit/1e921619e0ce6cb85a97a436a0df95e89eb11680))
* **resources:** workspace, GRC entity, and work-item commands ([4e97a08](https://github.com/episki/episki-cli/commit/4e97a089ca758cfffe935bcce8ab02c9ff07aff1))


### Bug Fixes

* **auth:** surface GoTrue error details; 15-minute timeout for email login ([b8215ff](https://github.com/episki/episki-cli/commit/b8215ff51021170153ae0beac89b641db4b427b9))
