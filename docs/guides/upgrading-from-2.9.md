---
page_title: "CloudSigma: Upgrading from version 2.9"
description: |-
  Changes to check when you upgrade the CloudSigma provider from version 2.9
---

# Upgrading from Version 2.9

Existing state and `drive` and `network` blocks continue to work. Run
`terraform plan` after you upgrade and review it before you apply.

## Change your configuration

* Remove `id` from any `cloudsigma_server` or `cloudsigma_drive` resource that
sets it. It is now read-only.

## Servers

* A server that is already stopped stays stopped after a change. Version 2.9
started it.
* Changes to `ssh_keys` are now sent to the server. Version 2.9 restarted the
server without sending them.
* When you change network cards, the provider now sends the MAC addresses of the
existing cards so that they are kept. Version 2.9 left them out.
* `tags = []`, `ssh_keys = []`, `enclave_page_caches = []` and `meta = {}` now remove
the existing values. Version 2.9 did not send empty values.

## Drives

* Changing a drive no longer starts stopped servers that it is attached to.
* Resizing a drive still stops the running servers it is attached to and starts
them again. They are now started again even if the resize fails.
* `tags = []` now removes every tag.

## Partner locations

The provider now uses the published API address for `cai`, `dub`, `gbe`, `gbe2`,
`mty`, `pom`, `ruh` and `wdc`. Version 2.9 did not connect to the right address
for these locations.
