# Changelog

## [0.1.1](https://github.com/bitwise-media-group/ktiro/compare/v0.1.0...v0.1.1) (2026-11-29)


### Bug Fixes

* **release:** notarize every release and publish a Homebrew cask ([f40eb8a](https://github.com/bitwise-media-group/ktiro/commit/f40eb8a6ae387d4bf0feced23fcfc093c8bf42f3))
* **release:** publish signed ktiro binaries and install them in intents repositories ([cb95a28](https://github.com/bitwise-media-group/ktiro/commit/cb95a2848a2b59ef6dd512afdecb33091d9e6d05))
* **release:** tag template releases with the org's -- separator ([220ffbe](https://github.com/bitwise-media-group/ktiro/commit/220ffbe280a493babb71802adf46c17d944a035a))

## 0.1.0 (2026-11-29)


### Features

* add the ktiro prototype UI ([0796bd0](https://github.com/bitwise-media-group/ktiro/commit/0796bd004cdf9d2336224885019af4816cff72af))
* **cli:** add the ktiro CLI skeleton and the Tenant CRD ([fe9447c](https://github.com/bitwise-media-group/ktiro/commit/fe9447c5e066aa821c36a7084057fbd69f843c2e))
* **crypto:** envelope-encrypt subject data under per-tenant KMS keys ([43c9e4c](https://github.com/bitwise-media-group/ktiro/commit/43c9e4ca1d6bfdae0a5f3ebe23781ccb1b1c0e67))
* **deploy:** publish ktiro's image and manifests with patchy ([501aa76](https://github.com/bitwise-media-group/ktiro/commit/501aa76b76df500b08042cb7d2201483548221ae))
* **deploy:** serve ktiro from a compiled bun server on distroless ([004d183](https://github.com/bitwise-media-group/ktiro/commit/004d1835ec2412eac3fd5cf9f8c9bf08223e8493))
* **manifests:** add an optional CloudNativePG database for ktiro ([e2751a1](https://github.com/bitwise-media-group/ktiro/commit/e2751a173fa1533e00a43a9357250307376407b1))
* model intents, phases, gates and the Ledgerline demo tenant ([45506dc](https://github.com/bitwise-media-group/ktiro/commit/45506dcf52269d66a1f089e2b676535ae4c6d10a))
* **modules:** add tenant KMS keys and database secrets to modules/google ([9397593](https://github.com/bitwise-media-group/ktiro/commit/939759394b942c6630be1cbe8d2e591d1d7b3946))
* **modules:** install ktiro on GKE through modules/application ([09f8023](https://github.com/bitwise-media-group/ktiro/commit/09f8023120763fda41f306144312599b10cfc9dd))
* **oci:** pull, verify, update and publish templates as signed OCI artifacts ([f8d01f7](https://github.com/bitwise-media-group/ktiro/commit/f8d01f78264b5033252caaf5711f8e3155c6a267))
* **records:** lint intents repositories and scaffold new intents ([b50fa10](https://github.com/bitwise-media-group/ktiro/commit/b50fa1075942bb850b8515809e2dba2c58d470e4))
* **records:** lint runs, policy, deployments and evidence ([781ece3](https://github.com/bitwise-media-group/ktiro/commit/781ece3aecd185220f98f0afb1cfacc22b647eb1))
* **store:** add the PostgreSQL store with row-level security ([3b25990](https://github.com/bitwise-media-group/ktiro/commit/3b25990a001a0d7ceadc705a8a616e974b078109))
* **template:** adopt baseline repositories and pin each lock's channel and signer ([c2813e0](https://github.com/bitwise-media-group/ktiro/commit/c2813e0bd643c14dfca3d1009ba0233d1505923f))
* **template:** render, diff and three-way update templates from a directory ([acfd01d](https://github.com/bitwise-media-group/ktiro/commit/acfd01dfaa87bdcb69d797433b7aa8d07816b935))
* **ui:** highlight code in previews, agent definitions and markdown ([b6a0eae](https://github.com/bitwise-media-group/ktiro/commit/b6a0eae1cf3f422bad5f2620434ba03120d3cd3d))


### Bug Fixes

* **crypto:** call Cloud KMS directly instead of through tink-go-gcpkms ([1056d8b](https://github.com/bitwise-media-group/ktiro/commit/1056d8be0eb1f553d6eed11ac4ec736ee36bfa4c))
* **deploy:** run on distroless base-nossl instead of cc ([cd313ce](https://github.com/bitwise-media-group/ktiro/commit/cd313ce588a9ff407f5e905d74d28431a01c66e4))
* **deps:** update aws-actions/configure-aws-credentials action to v6.3.1 ([#3](https://github.com/bitwise-media-group/ktiro/issues/3)) ([9416c0b](https://github.com/bitwise-media-group/ktiro/commit/9416c0b8b1081cea2b038ec8acd1966696414ea8))
* **deps:** update aws-sdk-go-v2 monorepo ([#4](https://github.com/bitwise-media-group/ktiro/issues/4)) ([61ee173](https://github.com/bitwise-media-group/ktiro/commit/61ee1736ba084649af1a2b092710e654180d4de4))
* **deps:** update module github.com/bmatcuk/doublestar/v4 to v4.10.7 ([#5](https://github.com/bitwise-media-group/ktiro/issues/5)) ([594000b](https://github.com/bitwise-media-group/ktiro/commit/594000b01db08cd03fa4fa063b45575275dd27c6))
* **deps:** update module github.com/fergusstrange/embedded-postgres to v2 ([#12](https://github.com/bitwise-media-group/ktiro/issues/12)) ([83c09b9](https://github.com/bitwise-media-group/ktiro/commit/83c09b9035c11122de63c6c2c9ba1e87fb92d847))
* **deps:** update module k8s.io/apimachinery to v0.37.3 ([#6](https://github.com/bitwise-media-group/ktiro/issues/6)) ([1dde52d](https://github.com/bitwise-media-group/ktiro/commit/1dde52d4fd2b255b26c2d13d3090ba05954fc1f1))
* **template:** bound the allocations CodeQL flags as overflowable ([258aa7f](https://github.com/bitwise-media-group/ktiro/commit/258aa7f8228f3172b43564198dc78dba69cacacc))
* **template:** check the template doc's example parses, not that it equals the toolchain ([c7cd43f](https://github.com/bitwise-media-group/ktiro/commit/c7cd43fd8ed8ae11519a34cca41a9e5c28a5cbb9))
* **template:** ignore metadata.version when checking the template doc's example ([f812202](https://github.com/bitwise-media-group/ktiro/commit/f812202a530c085a5b096b93d03d3bcc93626c5f))
* **ui:** escape quotes in highlighted code's class attributes ([317f658](https://github.com/bitwise-media-group/ktiro/commit/317f6585aae5a8c010966ee733711b82f3e57fa5))
