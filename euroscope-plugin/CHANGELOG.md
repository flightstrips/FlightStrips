# Changelog

## [2.12.0](https://github.com/flightstrips/FlightStrips/compare/plugin/v2.11.0...plugin/v2.12.0) (2027-01-01)


### Features

* make the EuroScope plugin panel easier to read ([#1665](https://github.com/flightstrips/FlightStrips/issues/1665)) ([677afa8](https://github.com/flightstrips/FlightStrips/commit/677afa8ae291131f0d9c6dc75098ec1f4c960342))
* **playback:** ask whether to record a session ([#1671](https://github.com/flightstrips/FlightStrips/issues/1671)) ([4964020](https://github.com/flightstrips/FlightStrips/commit/4964020d6fc45f1ef16cedff34f5861605264de3))
* **playback:** show when a session is recorded and let controllers stop it ([#1660](https://github.com/flightstrips/FlightStrips/issues/1660)) ([73931e5](https://github.com/flightstrips/FlightStrips/commit/73931e596d40a190329c6363ae10822d85bb3bdc))
* **playback:** upload radio audio when the controller chooses it ([#1663](https://github.com/flightstrips/FlightStrips/issues/1663)) ([5c42627](https://github.com/flightstrips/FlightStrips/commit/5c42627519c6ed0aa26d5ac408d0abeac9bbe261))


### Bug Fixes

* **playback:** say that radio audio is also saved for sessions that are not recorded ([#1674](https://github.com/flightstrips/FlightStrips/issues/1674)) ([7b2338b](https://github.com/flightstrips/FlightStrips/commit/7b2338bc33faca443f0d0fe6422e785b5d443460))
* **playback:** upload the radio audio of short recordings ([#1672](https://github.com/flightstrips/FlightStrips/issues/1672)) ([6c59834](https://github.com/flightstrips/FlightStrips/commit/6c598348730563022bba8da7a69921f877eae5cf))

## [2.11.0](https://github.com/flightstrips/FlightStrips/compare/plugin/v2.10.0...plugin/v2.11.0) (2027-01-01)


### Features

* **playback:** let the plugin keep sessions until they are saved ([#1650](https://github.com/flightstrips/FlightStrips/issues/1650)) ([bd13a94](https://github.com/flightstrips/FlightStrips/commit/bd13a9474fb5d0a8d609cacaa0e1568eb54e884b)), refs [#1643](https://github.com/flightstrips/FlightStrips/issues/1643)
* **playback:** record TrackAudio radio audio on the controller's PC ([#1648](https://github.com/flightstrips/FlightStrips/issues/1648)) ([025ebf1](https://github.com/flightstrips/FlightStrips/commit/025ebf1cda8d6fe929b49631a41f6da0376bec71))

## [2.10.0](https://github.com/flightstrips/FlightStrips/compare/plugin/v2.9.4...plugin/v2.10.0) (2026-12-26)


### Features

* **aman:** let controllers show gain and loss throughout a hold ([#1543](https://github.com/flightstrips/FlightStrips/issues/1543)) ([64b7fb6](https://github.com/flightstrips/FlightStrips/commit/64b7fb6d6644df45f9fb231289d0e94032cf1fe2))

## [2.9.4](https://github.com/flightstrips/FlightStrips/compare/plugin/v2.9.3...plugin/v2.9.4) (2026-12-21)


### Bug Fixes

* **aman:** show landing gain and loss during EuroScope holds ([#1475](https://github.com/flightstrips/FlightStrips/issues/1475)) ([2dd2004](https://github.com/flightstrips/FlightStrips/commit/2dd200496e5e66f74557977e1a3d2387fcc5549d))

## [2.9.3](https://github.com/flightstrips/FlightStrips/compare/plugin/v2.9.2...plugin/v2.9.3) (2026-12-18)


### Bug Fixes

* **aman:** show the planned holding EAT in EuroScope tags and flight lists ([#1418](https://github.com/flightstrips/FlightStrips/issues/1418)) ([6f7c335](https://github.com/flightstrips/FlightStrips/commit/6f7c335bf89b166d315fa14035c6e6249832b996))

## [2.9.2](https://github.com/flightstrips/FlightStrips/compare/plugin/v2.9.1...plugin/v2.9.2) (2026-12-17)


### Bug Fixes

* **playback:** record only the primary EuroScope instance in proxy setups ([#1388](https://github.com/flightstrips/FlightStrips/issues/1388)) ([dd62ef5](https://github.com/flightstrips/FlightStrips/commit/dd62ef5d4e6ae47bfd48dc7b310e76e3d5bb707f))
* **playback:** synchronize radar tag clearances with EuroScope assignments ([#1386](https://github.com/flightstrips/FlightStrips/issues/1386)) ([ec90282](https://github.com/flightstrips/FlightStrips/commit/ec902823bb881e72f161443830c6e5f451a47e56))

## [2.9.1](https://github.com/flightstrips/FlightStrips/compare/plugin/v2.9.0...plugin/v2.9.1) (2026-12-15)


### Bug Fixes

* **playback:** prevent competing EuroScope recording uploads ([#1382](https://github.com/flightstrips/FlightStrips/issues/1382)) ([552572a](https://github.com/flightstrips/FlightStrips/commit/552572ad6ce49985fd30f4acdef84ec82878f75a))

## [2.9.0](https://github.com/flightstrips/FlightStrips/compare/plugin/v2.8.0...plugin/v2.9.0) (2026-12-15)


### Features

* **recordings:** archive controller sessions automatically ([#1366](https://github.com/flightstrips/FlightStrips/issues/1366)) ([3e37b7c](https://github.com/flightstrips/FlightStrips/commit/3e37b7c04d8f91670547bb3fcf9908a4dfddea95))

## [2.8.0](https://github.com/flightstrips/FlightStrips/compare/plugin/v2.7.4...plugin/v2.8.0) (2026-12-13)


### Features

* **aman:** send holding EAT to a controller callsign ([#1277](https://github.com/flightstrips/FlightStrips/issues/1277)) ([8b28594](https://github.com/flightstrips/FlightStrips/commit/8b28594d9ab3c1502a3dd549af93ed34cb8e5c14))


### Bug Fixes

* **aman:** deliver EuroScope guidance without granting EKCH master eligibility ([#1296](https://github.com/flightstrips/FlightStrips/issues/1296)) ([5469a41](https://github.com/flightstrips/FlightStrips/commit/5469a415710361b075ab2a2066da7f5d99f6ed2d))

## [2.7.4](https://github.com/flightstrips/FlightStrips/compare/plugin/v2.7.3...plugin/v2.7.4) (2026-12-09)


### Bug Fixes

* **session:** coalesce weather refreshes and verify airport isolation ([#1091](https://github.com/flightstrips/FlightStrips/issues/1091)) ([0fb5e06](https://github.com/flightstrips/FlightStrips/commit/0fb5e06958691e1bc5399527564af85de768733d))
* **session:** configure regional airport eligibility and sector hints ([#1095](https://github.com/flightstrips/FlightStrips/issues/1095)) ([a066010](https://github.com/flightstrips/FlightStrips/commit/a066010161938f6b8d1e78ad92de201fd43ffa0f))

## [2.7.3](https://github.com/flightstrips/FlightStrips/compare/plugin/v2.7.2...plugin/v2.7.3) (2026-11-29)


### Bug Fixes

* **loader:** target Windows 7 and log DLL load errors ([#1236](https://github.com/flightstrips/FlightStrips/issues/1236)) ([752a61b](https://github.com/flightstrips/FlightStrips/commit/752a61b8f2d8c71db4b83b5d981f5b46b5403c9d))

## [2.7.2](https://github.com/flightstrips/FlightStrips/compare/plugin/v2.7.1...plugin/v2.7.2) (2026-11-25)


### Bug Fixes

* **handoff:** retry automatic EuroScope transfers ([#1229](https://github.com/flightstrips/FlightStrips/issues/1229)) ([c9a4e72](https://github.com/flightstrips/FlightStrips/commit/c9a4e720cfe6fddc472c15dc7a8ff09d8906141d))
* **strip:** release tower tags on departure ROF requests ([#1227](https://github.com/flightstrips/FlightStrips/issues/1227)) ([e741da8](https://github.com/flightstrips/FlightStrips/commit/e741da81ccc80f39f192adbbbe30ae32ecaa6a35))

## [2.7.1](https://github.com/flightstrips/FlightStrips/compare/plugin/v2.7.0...plugin/v2.7.1) (2026-11-19)


### Bug Fixes

* **vacs:** validate next-sector calls and show a phone icon ([1e10b78](https://github.com/flightstrips/FlightStrips/commit/1e10b78649de33cbe792b454090d8de66dcec2ab))

## [2.7.0](https://github.com/flightstrips/FlightStrips/compare/plugin/v2.6.1...plugin/v2.7.0) (2026-11-19)


### Features

* **vacs:** add next-sector calling tag ([#1197](https://github.com/flightstrips/FlightStrips/issues/1197)) ([84d79fd](https://github.com/flightstrips/FlightStrips/commit/84d79fd6861707beb6a92d0b25cbffa0eb2e6418))


### Bug Fixes

* **aman:** keep holding cleared altitudes synchronized ([#1184](https://github.com/flightstrips/FlightStrips/issues/1184)) ([e69ed35](https://github.com/flightstrips/FlightStrips/commit/e69ed35c02befed3daf65fba4a613f22d416bb8d))
* **websocket:** recover stalled connections and preserve board state ([#1189](https://github.com/flightstrips/FlightStrips/issues/1189)) ([2148642](https://github.com/flightstrips/FlightStrips/commit/2148642a8790219fd2e3ee399512fbf7e0db4f11))

## [2.6.1](https://github.com/flightstrips/FlightStrips/compare/plugin/v2.6.0...plugin/v2.6.1) (2026-11-15)


### Bug Fixes

* **vacs:** align EuroScope call controls with VACS 3.x ([#1170](https://github.com/flightstrips/FlightStrips/issues/1170)) ([fd26ed1](https://github.com/flightstrips/FlightStrips/commit/fd26ed1e0dc69b0fe2e7a224f9f944ef48bfe778))
* **vacs:** relay browser controls through the selected plugin ([#1168](https://github.com/flightstrips/FlightStrips/issues/1168)) ([efad871](https://github.com/flightstrips/FlightStrips/commit/efad8711f8904e473267c572f82bb5f8001a9d96))

## [2.6.0](https://github.com/flightstrips/FlightStrips/compare/plugin/v2.5.2...plugin/v2.6.0) (2026-11-15)


### Features

* **aman:** synchronize aircraft selection from EuroScope ([#1141](https://github.com/flightstrips/FlightStrips/issues/1141)) ([128322a](https://github.com/flightstrips/FlightStrips/commit/128322aa2e91bf6c62784bf78bedaf72c1109b50))


### Bug Fixes

* **aman:** keep forecast markers off EuroScope tags ([#1164](https://github.com/flightstrips/FlightStrips/issues/1164)) ([6de931c](https://github.com/flightstrips/FlightStrips/commit/6de931c991190f18d7835fb79efe97e3be1479dd))
* **aman:** show guidance for concerned unassumed aircraft ([#1140](https://github.com/flightstrips/FlightStrips/issues/1140)) ([35efdbb](https://github.com/flightstrips/FlightStrips/commit/35efdbb00e55b7ea1d1a0a6c9bbcca28ef8b206f))
* **aman:** show holding release guidance from EAT minus four minutes ([#1137](https://github.com/flightstrips/FlightStrips/issues/1137)) ([a4a960e](https://github.com/flightstrips/FlightStrips/commit/a4a960e200496f3bab5a7938c4a7bd07495b301b))
* **aman:** stabilize early TMA release forecasts ([#1163](https://github.com/flightstrips/FlightStrips/issues/1163)) ([e761afc](https://github.com/flightstrips/FlightStrips/commit/e761afcac89eeae2fe25fddfa60a31c5f5dc4236))
* **session:** preserve observations across airport memberships ([#1144](https://github.com/flightstrips/FlightStrips/issues/1144)) ([310e6e1](https://github.com/flightstrips/FlightStrips/commit/310e6e16329e9a115e7f5ec34b9d95c3cdb43f79))

## [2.5.2](https://github.com/flightstrips/FlightStrips/compare/plugin/v2.5.1...plugin/v2.5.2) (2026-11-10)


### Bug Fixes

* **aman:** align guidance colours with prediction freshness ([#1125](https://github.com/flightstrips/FlightStrips/issues/1125)) ([986f667](https://github.com/flightstrips/FlightStrips/commit/986f667f30e91d0601671f00dc919275faefd4d2))
* **websocket:** allow more time for opening handshakes ([#1119](https://github.com/flightstrips/FlightStrips/issues/1119)) ([53d0ea8](https://github.com/flightstrips/FlightStrips/commit/53d0ea885c9223bbd1fe476a471dc2dde382fa5e))

## [2.5.1](https://github.com/flightstrips/FlightStrips/compare/plugin/v2.5.0...plugin/v2.5.1) (2026-11-09)


### Bug Fixes

* **vacs:** log the version once without requiring a specific release ([#1107](https://github.com/flightstrips/FlightStrips/issues/1107)) ([ea97b42](https://github.com/flightstrips/FlightStrips/commit/ea97b42ad6ef3a21dfbdb849f523d2e462012bb8))

## [2.5.0](https://github.com/flightstrips/FlightStrips/compare/plugin/v2.4.1...plugin/v2.5.0) (2026-11-06)


### Features

* **session:** add typed plugin membership protocol context ([#1046](https://github.com/flightstrips/FlightStrips/issues/1046)) ([1ddb39a](https://github.com/flightstrips/FlightStrips/commit/1ddb39a9b7ba115d44d3058938b30930a3ac3c07))
* **session:** elect and fence masters independently per membership ([#1052](https://github.com/flightstrips/FlightStrips/issues/1052)) ([d303af0](https://github.com/flightstrips/FlightStrips/commit/d303af0c8d4d5ab07f04c598a15d2b7ec8ff74d3))
* **session:** maintain independent plugin memberships and inventories ([#1049](https://github.com/flightstrips/FlightStrips/issues/1049)) ([057ebfc](https://github.com/flightstrips/FlightStrips/commit/057ebfc4d3da75ce737dbcd5f0129030b60c2272))
* **session:** rejoin airports automatically through retained control connections ([#1076](https://github.com/flightstrips/FlightStrips/issues/1076)) ([119fd91](https://github.com/flightstrips/FlightStrips/commit/119fd917001a44e934b7b280e07038f468906df8))
* **session:** retain control presence and authorize membership discovery ([#1053](https://github.com/flightstrips/FlightStrips/issues/1053)) ([f52d1cd](https://github.com/flightstrips/FlightStrips/commit/f52d1cd63ce1fb83f2276bd4e82b2d3e0af4fa80))
* **strip:** release tower tags on approach and centre ROF requests ([#967](https://github.com/flightstrips/FlightStrips/issues/967)) ([18c1d6b](https://github.com/flightstrips/FlightStrips/commit/18c1d6b0ccb7ab98126c54816ea7dec57be104eb))

## [2.4.1](https://github.com/flightstrips/FlightStrips/compare/plugin/v2.4.0...plugin/v2.4.1) (2026-10-27)


### Bug Fixes

* **aman:** isolate degraded aircraft and preserve arrival guidance ([#950](https://github.com/flightstrips/FlightStrips/issues/950)) ([b955150](https://github.com/flightstrips/FlightStrips/commit/b955150bd7599e4345d8b950215ddcb76a0f8398))

## [2.4.0](https://github.com/flightstrips/FlightStrips/compare/plugin/v2.3.1...plugin/v2.4.0) (2026-10-25)


### Features

* **vacs:** add native call controls and optional minimized row ([#926](https://github.com/flightstrips/FlightStrips/issues/926)) ([1e013ab](https://github.com/flightstrips/FlightStrips/commit/1e013ab144651d4d2f48633acd87cea00f1d1e2e))


### Bug Fixes

* **aman:** stabilize predictions while preserving automatic STAR promotion ([#939](https://github.com/flightstrips/FlightStrips/issues/939)) ([01bea82](https://github.com/flightstrips/FlightStrips/commit/01bea82b5d71d0a2e67d351efa73054ab22ce658))

## [2.3.1](https://github.com/flightstrips/FlightStrips/compare/plugin/v2.3.0...plugin/v2.3.1) (2026-10-19)


### Bug Fixes

* **session:** keep the master indicator visible outside stats ([#924](https://github.com/flightstrips/FlightStrips/issues/924)) ([63e7ab0](https://github.com/flightstrips/FlightStrips/commit/63e7ab07e9494821731817c2c0cfe0a09e0369e1))

## [2.3.0](https://github.com/flightstrips/FlightStrips/compare/plugin/v2.2.0...plugin/v2.3.0) (2026-10-18)


### Features

* **session:** show the FS master across controller interfaces ([#918](https://github.com/flightstrips/FlightStrips/issues/918)) ([52fbeac](https://github.com/flightstrips/FlightStrips/commit/52fbeacc85ee96f67d503871facd6ae49d1eecf1))
* **strip:** add text-pilot messaging workflows ([#907](https://github.com/flightstrips/FlightStrips/issues/907)) ([b809cea](https://github.com/flightstrips/FlightStrips/commit/b809cea428ce2f014e8b1012a6abdabe9b09e397))
* **strip:** refine controller workflows and departure controls ([#885](https://github.com/flightstrips/FlightStrips/issues/885)) ([b33f1ad](https://github.com/flightstrips/FlightStrips/commit/b33f1ad33f6985c0b61325535b1a28ebeaf4b0e9))


### Bug Fixes

* fill AMAN spacing gaps and restore plugin UTF-8 filtering ([#920](https://github.com/flightstrips/FlightStrips/issues/920)) ([b72459c](https://github.com/flightstrips/FlightStrips/commit/b72459c3fba9ca7cd6a081ee6cdfc16af9dac898))

## [2.2.0](https://github.com/flightstrips/FlightStrips/compare/plugin/v2.1.7...plugin/v2.2.0) (2026-10-09)


### Features

* **cdm:** add de-icing workflow and controller UI polish ([#858](https://github.com/flightstrips/FlightStrips/issues/858)) ([9373bb3](https://github.com/flightstrips/FlightStrips/commit/9373bb3ef2512ffb60d17f01cc018ff52d88072e))
* **strip:** add EAT and shared scratch pad tag items ([#853](https://github.com/flightstrips/FlightStrips/issues/853)) ([6c9c33d](https://github.com/flightstrips/FlightStrips/commit/6c9c33d6781ba30e03249b39e4fee3c4646fbdff))

## [2.1.7](https://github.com/flightstrips/FlightStrips/compare/plugin/v2.1.6...plugin/v2.1.7) (2026-10-04)


### Bug Fixes

* **aman:** correct gain/loss display and controller visibility ([#841](https://github.com/flightstrips/FlightStrips/issues/841)) ([4db5521](https://github.com/flightstrips/FlightStrips/commit/4db5521ad31aebe0bd269295969a234ac6e2444d))
* **aman:** stabilize arrival guidance and isolate session queues ([#842](https://github.com/flightstrips/FlightStrips/issues/842)) ([6935e16](https://github.com/flightstrips/FlightStrips/commit/6935e16a9931e00c14c6c5249a6e7731e26dc73e))
* correct CDM timing and recover controller sessions ([#839](https://github.com/flightstrips/FlightStrips/issues/839)) ([3e25066](https://github.com/flightstrips/FlightStrips/commit/3e25066224831f7098bcf8105b025117e407932f))

## [2.1.6](https://github.com/flightstrips/FlightStrips/compare/plugin/v2.1.5...plugin/v2.1.6) (2026-10-04)


### Bug Fixes

* **aman:** hide gain-loss guidance for untracked aircraft ([#832](https://github.com/flightstrips/FlightStrips/issues/832)) ([47dad99](https://github.com/flightstrips/FlightStrips/commit/47dad993173ca920f1369dea05a5f160a2d31cb0))
* **aman:** retain session timing and restore holding updates ([#838](https://github.com/flightstrips/FlightStrips/issues/838)) ([718ceb9](https://github.com/flightstrips/FlightStrips/commit/718ceb9eb571b146bcd99e4f75c87b08ad0b351e))

## [2.1.5](https://github.com/flightstrips/FlightStrips/compare/plugin/v2.1.4...plugin/v2.1.5) (2026-09-28)


### Bug Fixes

* **aman:** retain holding EATs across ownership changes ([#778](https://github.com/flightstrips/FlightStrips/issues/778)) ([bb3daaf](https://github.com/flightstrips/FlightStrips/commit/bb3daaf75b1524f08be0b881b7ea8715c835ab94))

## [2.1.4](https://github.com/flightstrips/FlightStrips/compare/plugin/v2.1.3...plugin/v2.1.4) (2026-09-20)


### Bug Fixes

* keep EuroScope windows inside radar area ([#765](https://github.com/flightstrips/FlightStrips/issues/765)) ([d12b5db](https://github.com/flightstrips/FlightStrips/commit/d12b5db6932f68f8733588228431a8759e68a878))

## [2.1.3](https://github.com/flightstrips/FlightStrips/compare/plugin/v2.1.2...plugin/v2.1.3) (2026-09-20)


### Bug Fixes

* **strip:** report TopSky holds reliably ([#763](https://github.com/flightstrips/FlightStrips/issues/763)) ([74c6f76](https://github.com/flightstrips/FlightStrips/commit/74c6f76c826b21dfa49d0026e8edbac2159f4fd1))

## [2.1.2](https://github.com/flightstrips/FlightStrips/compare/plugin/v2.1.1...plugin/v2.1.2) (2026-09-15)


### Bug Fixes

* **aman:** match flights by callsign and preserve gain-loss tags ([#758](https://github.com/flightstrips/FlightStrips/issues/758)) ([1657909](https://github.com/flightstrips/FlightStrips/commit/1657909071ebb7b165165cc10efec6a6bc0b4e97))

## [2.1.1](https://github.com/flightstrips/FlightStrips/compare/plugin/v2.1.0...plugin/v2.1.1) (2026-09-15)


### Bug Fixes

* **aman:** hide gain loss guidance in holds and TMA ([#755](https://github.com/flightstrips/FlightStrips/issues/755)) ([79c2c83](https://github.com/flightstrips/FlightStrips/commit/79c2c83a899a26ffe75dde010654bb751c3e2315))
* **session:** reduce sync database work and preserve authoritative updates ([#753](https://github.com/flightstrips/FlightStrips/issues/753)) ([17860db](https://github.com/flightstrips/FlightStrips/commit/17860db85ddf2ee3a4c61da7d0e9a52ae64e3f8e))

## [2.1.0](https://github.com/flightstrips/FlightStrips/compare/plugin/v2.0.0...plugin/v2.1.0) (2026-09-13)


### Features

* **aman:** add feeder-fix ETA state ([#633](https://github.com/flightstrips/FlightStrips/issues/633)) ([383cec0](https://github.com/flightstrips/FlightStrips/commit/383cec05939b4002daf6c9117248ace36e666fe5))
* **aman:** expose explicit terminal identities ([#631](https://github.com/flightstrips/FlightStrips/issues/631)) ([86b7ae9](https://github.com/flightstrips/FlightStrips/commit/86b7ae9ae26fde23165519825e064a6946192d89))
* **aman:** write holding release times to TopSky ([#725](https://github.com/flightstrips/FlightStrips/issues/725)) ([d865262](https://github.com/flightstrips/FlightStrips/commit/d865262273de30bd7036ca5b975f7583e9cff28d))
* **coordination:** correlate accepted requests with clearances ([#709](https://github.com/flightstrips/FlightStrips/issues/709)) ([f228c04](https://github.com/flightstrips/FlightStrips/commit/f228c047e0697fedbff8a3171349bb751f4ee5bd))


### Bug Fixes

* **aman:** color EuroScope gain-loss guidance ([#724](https://github.com/flightstrips/FlightStrips/issues/724)) ([28b9136](https://github.com/flightstrips/FlightStrips/commit/28b91363d9864a2fd03d45f1f96bddd31d523a22))
* **aman:** hide gain loss tag for unrelated flights ([#719](https://github.com/flightstrips/FlightStrips/issues/719)) ([5b4a0a7](https://github.com/flightstrips/FlightStrips/commit/5b4a0a770c97cf35da694e6e031ff7a11bbea709))
* **aman:** stabilize reconciliation and gain-loss updates ([#726](https://github.com/flightstrips/FlightStrips/issues/726)) ([e9e0f12](https://github.com/flightstrips/FlightStrips/commit/e9e0f12fa5913ad23a933d7dd2518e3d1a3a32ab))

## [2.0.0](https://github.com/flightstrips/FlightStrips/compare/plugin/v1.0.0...plugin/v2.0.0) (2026-09-11)


### ⚠ BREAKING CHANGES

* **websocket:** EuroScope websocket clients must use the protobuf envelope protocol; JSON clients are no longer supported.

### Features

* **aman:** accept authenticated direct-to facts ([#575](https://github.com/flightstrips/FlightStrips/issues/575)) ([df4dde1](https://github.com/flightstrips/FlightStrips/commit/df4dde132eaa1da6b46630b15768bb7232227ca1))
* **aman:** add EuroScope gain-loss tag ([#574](https://github.com/flightstrips/FlightStrips/issues/574)) ([0acd6f5](https://github.com/flightstrips/FlightStrips/commit/0acd6f56e29eb5f26cd31fe22f565481099eeac6))
* **aman:** stream gain-loss replacements to EuroScope ([#573](https://github.com/flightstrips/FlightStrips/issues/573)) ([f53cbf3](https://github.com/flightstrips/FlightStrips/commit/f53cbf3d776348aeef5791ee92d00e6851c5b44f))
* **websocket:** replace JSON transport with protobuf ([#598](https://github.com/flightstrips/FlightStrips/issues/598)) ([2612c56](https://github.com/flightstrips/FlightStrips/commit/2612c5613ecb70f27fe37840eb859a02f36d523f))

## [1.0.0](https://github.com/flightstrips/FlightStrips/compare/plugin/v0.21.0...plugin/v1.0.0) (2026-09-03)


### ⚠ BREAKING CHANGES

* **cdm:** unify TOBT and sequencing authority ([#492](https://github.com/flightstrips/FlightStrips/issues/492))

### Features

* read TopSky holding clearances and carry them to the frontend ([#476](https://github.com/flightstrips/FlightStrips/issues/476)) ([95e3bbc](https://github.com/flightstrips/FlightStrips/commit/95e3bbce7a0881d937fbf0a511f1b0f28824f40e))


### Bug Fixes

* **cdm:** unify TOBT and sequencing authority ([#492](https://github.com/flightstrips/FlightStrips/issues/492)) ([a001118](https://github.com/flightstrips/FlightStrips/commit/a0011189ddd6ccc88c2a50214a9d6ea3eac046e5))
* harden synchronization, validation, and strip state ([#496](https://github.com/flightstrips/FlightStrips/issues/496)) ([2cb1d00](https://github.com/flightstrips/FlightStrips/commit/2cb1d00dc7cbd8f6e52d56de4fcdef5f0ae0b637))

## [0.21.0](https://github.com/flightstrips/FlightStrips/compare/plugin/v0.20.4...plugin/v0.21.0) (2026-08-09)


### Features

* **strip:** automate EKYT approach tracking ([#453](https://github.com/flightstrips/FlightStrips/issues/453)) ([1836a4b](https://github.com/flightstrips/FlightStrips/commit/1836a4bb4b04cfc348dfc9817d0991b69fed2f03))

## [0.20.4](https://github.com/flightstrips/FlightStrips/compare/plugin/v0.20.3...plugin/v0.20.4) (2026-07-28)


### Bug Fixes

* **authentication:** add redirect port fallbacks ([#447](https://github.com/flightstrips/FlightStrips/issues/447)) ([97ced36](https://github.com/flightstrips/FlightStrips/commit/97ced361d9f77a99925f66eca8db27a0669ef874))

## [0.20.3](https://github.com/flightstrips/FlightStrips/compare/plugin/v0.20.2...plugin/v0.20.3) (2026-07-27)


### Bug Fixes

* **squawk:** retry pending squawk generation ([#442](https://github.com/flightstrips/FlightStrips/issues/442)) ([d0d9ab8](https://github.com/flightstrips/FlightStrips/commit/d0d9ab885addf5d023f68d70af211c846497de9f))

## [0.20.2](https://github.com/flightstrips/FlightStrips/compare/plugin/v0.20.1...plugin/v0.20.2) (2026-07-24)


### Bug Fixes

* **stand:** target EuroScope stand updates ([#431](https://github.com/flightstrips/FlightStrips/issues/431)) ([f6a6618](https://github.com/flightstrips/FlightStrips/commit/f6a6618467d748160dddc8418aa1de482c017539))

## [0.20.1](https://github.com/flightstrips/FlightStrips/compare/plugin/v0.20.0...plugin/v0.20.1) (2026-07-24)


### Bug Fixes

* **strip:** sync ES flight plan when radar target arrives ([#423](https://github.com/flightstrips/FlightStrips/issues/423)) ([42b8037](https://github.com/flightstrips/FlightStrips/commit/42b8037dcb4405ff607dc771dfcf28217c5a5102))

## [0.20.0](https://github.com/flightstrips/FlightStrips/compare/plugin/v0.19.0...plugin/v0.20.0) (2026-07-18)


### Features

* **strip:** store arrival STAR ([#347](https://github.com/flightstrips/FlightStrips/issues/347)) ([02747f2](https://github.com/flightstrips/FlightStrips/commit/02747f28c25f9fd5e83655392164fdcbc49c5388))


### Bug Fixes

* **strip:** sync reassigned runways from EuroScope ([#350](https://github.com/flightstrips/FlightStrips/issues/350)) ([ca4a899](https://github.com/flightstrips/FlightStrips/commit/ca4a8991d587b510594e9331a85f369d338cfd35))

## [0.19.0](https://github.com/flightstrips/FlightStrips/compare/plugin/v0.18.0...plugin/v0.19.0) (2026-07-11)


### Features

* **cdm:** add E/TOBT tag item ([#266](https://github.com/flightstrips/FlightStrips/issues/266)) ([7d5f2a7](https://github.com/flightstrips/FlightStrips/commit/7d5f2a73498b6755be088a8c81eee68ae0b8bfb4))

## [0.18.0](https://github.com/flightstrips/FlightStrips/compare/plugin/v0.17.3...plugin/v0.18.0) (2026-07-07)


### Features

* add PrivateMessageSender and send_private_message event relay ([1ae21c7](https://github.com/flightstrips/FlightStrips/commit/1ae21c75ecc6a4e7f03a7ab70bcbd386e2e48a78)), closes [#221](https://github.com/flightstrips/FlightStrips/issues/221)
* **callsigns:** source spoken callsigns from the Euroscope plugin ([#234](https://github.com/flightstrips/FlightStrips/issues/234)) ([5354294](https://github.com/flightstrips/FlightStrips/commit/5354294c0afa48fb53174120a457bd49783680b5))
* **es-plugin:** add ECFMP restriction fields to CdmState and tag items ([5ffe133](https://github.com/flightstrips/FlightStrips/commit/5ffe133c950c08776b2ccc88d11f31cfd0d2faf8)), closes [#221](https://github.com/flightstrips/FlightStrips/issues/221)
* **es-plugin:** add mandatory route clearance support ([0b61699](https://github.com/flightstrips/FlightStrips/commit/0b616990b1ba0604b844ef0ce69464578ee8a8d9))


### Bug Fixes

* better logging for auth and retries ([#247](https://github.com/flightstrips/FlightStrips/issues/247)) ([3401b82](https://github.com/flightstrips/FlightStrips/commit/3401b824beafe686c224bfb5f42a27511d2d950e))
* **ecfmp:** resolve critical bugs in ECFMP restriction implementation ([9fd6a3e](https://github.com/flightstrips/FlightStrips/commit/9fd6a3e69c84913ab8d9bbf08fe978d58d6dc3fd)), closes [#221](https://github.com/flightstrips/FlightStrips/issues/221)
* **strip:** correct default airlines file path for spoken callsign resolution ([#260](https://github.com/flightstrips/FlightStrips/issues/260)) ([66c684c](https://github.com/flightstrips/FlightStrips/commit/66c684cc40f22c57b136157634fcad82afb33c34))

## [0.17.3](https://github.com/flightstrips/FlightStrips/compare/plugin/v0.17.2...plugin/v0.17.3) (2026-06-13)


### Bug Fixes

* force build ([c778ed8](https://github.com/flightstrips/FlightStrips/commit/c778ed860db3cb32075eebaf2a15a822c8ff86a4))

## [0.17.2](https://github.com/flightstrips/FlightStrips/compare/plugin/v0.17.1...plugin/v0.17.2) (2026-05-25)


### Bug Fixes

* **cdm:** batch websocket updates and cap backend memory ([76239a5](https://github.com/flightstrips/FlightStrips/commit/76239a536c8044f039bc2b1e9d388751a4bd3deb))

## [0.17.1](https://github.com/flightstrips/FlightStrips/compare/plugin/v0.17.0...plugin/v0.17.1) (2026-05-17)


### Bug Fixes

* **websocket:** restore ES connect timing ([6ec30c0](https://github.com/flightstrips/FlightStrips/commit/6ec30c0a30d1ee33adf75aeb176ab3729caedb83))

## [0.17.0](https://github.com/flightstrips/FlightStrips/compare/plugin/v0.16.0...plugin/v0.17.0) (2026-05-16)


### Features

* **backend,frontend,plugin:** track client versions ([7c6d509](https://github.com/flightstrips/FlightStrips/commit/7c6d509aac88cb49980bd3fb54fa61ec5e559c5a))


### Bug Fixes

* **backend,plugin:** log websocket close reasons ([7e70d44](https://github.com/flightstrips/FlightStrips/commit/7e70d44435f6dcb4de1bc6e4b49af6b4e5d399d9))

## [0.16.0](https://github.com/flightstrips/FlightStrips/compare/plugin/v0.15.0...plugin/v0.16.0) (2026-05-15)


### Features

* **vacs:** use controller LAN IP for associated frontends ([d1a32b0](https://github.com/flightstrips/FlightStrips/commit/d1a32b0223f4e589774b63982e502e418034d03a))

## [0.15.0](https://github.com/flightstrips/FlightStrips/compare/plugin/v0.14.1...plugin/v0.15.0) (2026-05-10)


### Features

* **ACDM:** sync EOBT to EuroScope ([edab28c](https://github.com/flightstrips/FlightStrips/commit/edab28c6e08e0075e0c9ccf2b5504f5bfde2025d))

## [0.14.1](https://github.com/flightstrips/FlightStrips/compare/plugin/v0.14.0...plugin/v0.14.1) (2026-05-04)


### Bug Fixes

* **loader:** abort startup on failed plugin updates ([aec0e22](https://github.com/flightstrips/FlightStrips/commit/aec0e22e095837b5c3baaefefaa518f770addc7f))

## [0.14.0](https://github.com/flightstrips/FlightStrips/compare/plugin/v0.13.1...plugin/v0.14.0) (2026-04-30)


### Features

* **strips:** add editable RNAV capability updates ([b38270e](https://github.com/flightstrips/FlightStrips/commit/b38270e523912442c60df23c8c61166fde1a3099))

## [0.13.1](https://github.com/flightstrips/FlightStrips/compare/plugin/v0.13.0...plugin/v0.13.1) (2026-04-26)


### Bug Fixes

* **strips:** correct arrival coordination flow ([56f3669](https://github.com/flightstrips/FlightStrips/commit/56f366959cf8dbf7dea82febd41a3b5f36987243))

## [0.13.0](https://github.com/flightstrips/FlightStrips/compare/plugin/v0.12.0...plugin/v0.13.0) (2026-04-25)


### Features

* **observer:** add read-only observer mode ([f919dc4](https://github.com/flightstrips/FlightStrips/commit/f919dc49a259610def9366037f4a8e8075d3c555))
* **plugin-sync:** alert runway config mismatches ([e0363ad](https://github.com/flightstrips/FlightStrips/commit/e0363ad35be80a47a2d96d90212916cfd02f274e))


### Bug Fixes

* **bootstrap:** show loaded plugin version on startup ([a75aadc](https://github.com/flightstrips/FlightStrips/commit/a75aadc83480358723aecb142b9f3d0599dd6623))

## [0.12.0](https://github.com/flightstrips/FlightStrips/compare/plugin/v0.11.1...plugin/v0.12.0) (2026-04-21)


### Features

* new metrics ([69aa8ef](https://github.com/flightstrips/FlightStrips/commit/69aa8ef1d7fef2e874b042e6f0ef5bb4bcb00274))

## [0.11.1](https://github.com/flightstrips/FlightStrips/compare/plugin/v0.11.0...plugin/v0.11.1) (2026-04-19)


### Bug Fixes

* **euroscope-plugin:** use live callsign lookups for strips ([#168](https://github.com/flightstrips/FlightStrips/issues/168)) ([7909484](https://github.com/flightstrips/FlightStrips/commit/7909484164cc38b82f2c838d8bc670bb5ce3fd06))

## [0.11.0](https://github.com/flightstrips/FlightStrips/compare/plugin/v0.10.0...plugin/v0.11.0) (2026-04-16)


### Features

* open app button in ES ([76c9332](https://github.com/flightstrips/FlightStrips/commit/76c933217b5de374106e1d0c8c609e6505c729ae))

## [0.10.0](https://github.com/flightstrips/FlightStrips/compare/plugin/v0.9.0...plugin/v0.10.0) (2026-04-12)


### Features

* CLR / PDC tag items and funnctions ([13a5f6e](https://github.com/flightstrips/FlightStrips/commit/13a5f6ebe590091812c9552ecfd054cdbfeafe5c))
* pdc remarks ([8179aea](https://github.com/flightstrips/FlightStrips/commit/8179aea9b93d8540d8041a12052566710a017b14))

## [0.9.0](https://github.com/flightstrips/FlightStrips/compare/plugin/v0.8.6...plugin/v0.9.0) (2026-04-11)


### Features

* Add connection selector ([c3b0ebf](https://github.com/flightstrips/FlightStrips/commit/c3b0ebfc2b2c1ff8d845e31e449aab477be98682))
* delay tag drop to after aircraft has landed ([be217b2](https://github.com/flightstrips/FlightStrips/commit/be217b2d0277c039e1518f8c6fb185015fd7db06))
* Implement CDM backend and EuroScope flow ([51d6a77](https://github.com/flightstrips/FlightStrips/commit/51d6a77676da6e211e5df9a274d067db1c02c529))


### Bug Fixes

* CDM options tag function ([f10be8f](https://github.com/flightstrips/FlightStrips/commit/f10be8ff18b2765847c4f27fcd849353b900b90a))
* remove IsReceived check ([8ccd66e](https://github.com/flightstrips/FlightStrips/commit/8ccd66e516ec891e3cce71030cf13860070431f0))

## [0.8.6](https://github.com/flightstrips/FlightStrips/compare/plugin/v0.8.5...plugin/v0.8.6) (2026-04-07)


### Bug Fixes

* faster reconnects ([f09d3ee](https://github.com/flightstrips/FlightStrips/commit/f09d3ee0dceaf974bc8aba4da165c117a8010595))

## [0.8.5](https://github.com/flightstrips/FlightStrips/compare/plugin/v0.8.4...plugin/v0.8.5) (2026-04-06)


### Bug Fixes

* Drop invalid UTF-8 chars ([fec2329](https://github.com/flightstrips/FlightStrips/commit/fec2329c1a10b530473ba40b24820b2ad2c6b6a3))
* enable ES plugin ([da48c67](https://github.com/flightstrips/FlightStrips/commit/da48c674d0af2713e0835bc6231141606779d469))

## [0.8.4](https://github.com/flightstrips/FlightStrips/compare/plugin/v0.8.3...plugin/v0.8.4) (2026-03-29)


### Bug Fixes

* potential crashes ([e31bed9](https://github.com/flightstrips/FlightStrips/commit/e31bed9285d2b92d265cd943348b440f90a5a665))

## [0.8.3](https://github.com/flightstrips/FlightStrips/compare/plugin/v0.8.2...plugin/v0.8.3) (2026-03-24)


### Bug Fixes

* disable ES plugin ([d2ac362](https://github.com/flightstrips/FlightStrips/commit/d2ac362dee0ac0c59a3477faca118bb4bf7bae5e))

## [0.8.2](https://github.com/flightstrips/FlightStrips/compare/plugin/v0.8.1...plugin/v0.8.2) (2026-03-24)


### Bug Fixes

* ES build ([#115](https://github.com/flightstrips/FlightStrips/issues/115)) ([c8211fa](https://github.com/flightstrips/FlightStrips/commit/c8211fae1ae4978b12796c27f99d82f5f931de5c))

## [0.8.1](https://github.com/flightstrips/FlightStrips/compare/plugin/v0.8.0...plugin/v0.8.1) (2026-03-24)


### Bug Fixes

* only set tobt on ready message ([0667dfe](https://github.com/flightstrips/FlightStrips/commit/0667dfe29baaa46155781fc271955d1ee0d28541))

## [0.8.0](https://github.com/flightstrips/FlightStrips/compare/plugin/v0.7.1...plugin/v0.8.0) (2026-03-23)


### Features

* enable ES plugin by default ([2aaab99](https://github.com/flightstrips/FlightStrips/commit/2aaab9982f0c77e2f7a8c31ca7fe4502ca76e218))
* Fast CDM ready ([6e3f3ae](https://github.com/flightstrips/FlightStrips/commit/6e3f3ae6f80e913f0dfcf566c22f7ae1ee616b02))
* Sync ES CDM data to backend ([5a4111c](https://github.com/flightstrips/FlightStrips/commit/5a4111c10eee4f86b4dc7284d0989a76b94db7bf))


### Bug Fixes

* change fast path to write to strip annotation ([3b72dc8](https://github.com/flightstrips/FlightStrips/commit/3b72dc89dc8f550a043bf5828345b75e67676877))

## [0.7.1](https://github.com/flightstrips/FlightStrips/compare/plugin/v0.7.0...plugin/v0.7.1) (2026-03-22)


### Bug Fixes

* Revert ES tests ([72f63a4](https://github.com/flightstrips/FlightStrips/commit/72f63a49a6cc715f6d3d3c95ef576f64ccc4a581))

## [0.7.0](https://github.com/flightstrips/FlightStrips/compare/plugin/v0.6.3...plugin/v0.7.0) (2026-03-20)


### Features

* Add tests for ES plugin ([9c84e0a](https://github.com/flightstrips/FlightStrips/commit/9c84e0a28d339cc0f6472e07b8d98baf3e68fd5d))
* Correct PDC ([8930e27](https://github.com/flightstrips/FlightStrips/commit/8930e27512f251c756ce38395989be0f2a5666c5))
* Create IFR / VFR flightplan ([07a158b](https://github.com/flightstrips/FlightStrips/commit/07a158b4fc96059fcf77e3002f1ea517f914c443))
* Send all aircrafts even if they have no FP ([756a1c8](https://github.com/flightstrips/FlightStrips/commit/756a1c861307e698718f7e41d703128aeb12a0de))
* **sids:** source available SIDs from EuroScope sync event ([43a1f1f](https://github.com/flightstrips/FlightStrips/commit/43a1f1f6eaa82bbb854a4967f7a5bf8e5705e8bd))


### Bug Fixes

* disingenuous between FP and no FP ([aa87d4f](https://github.com/flightstrips/FlightStrips/commit/aa87d4f39661a2286cee90e09d647af10b7a5cd1))
* euroscope does not send runway events ([7e1b776](https://github.com/flightstrips/FlightStrips/commit/7e1b77665baa6ff719fc9945ec15964f64c4d61c))
* possible hangs ([b0e8b52](https://github.com/flightstrips/FlightStrips/commit/b0e8b52e010fb3dc5852bb07d8b3e80d6967de70))
* reduce sync time when already online ([6d0f447](https://github.com/flightstrips/FlightStrips/commit/6d0f4471fb83bfc4c1e956720eb6de994a61a781))

## [0.6.3](https://github.com/flightstrips/FlightStrips/compare/plugin/v0.6.2...plugin/v0.6.3) (2026-03-15)


### Bug Fixes

* Vatsim auth ([95993da](https://github.com/flightstrips/FlightStrips/commit/95993da6755b263eb18c3b75fec1ccb3c6120302))

## [0.6.2](https://github.com/flightstrips/FlightStrips/compare/plugin/v0.6.1...plugin/v0.6.2) (2026-03-14)


### Bug Fixes

* loaclhost port ([7eea0de](https://github.com/flightstrips/FlightStrips/commit/7eea0de1c167f6453983556ca693b567468935ce))

## [0.6.1](https://github.com/flightstrips/FlightStrips/compare/plugin/v0.6.0...plugin/v0.6.1) (2026-03-12)


### Bug Fixes

* potential crashes ([d5aa56a](https://github.com/flightstrips/FlightStrips/commit/d5aa56a5768e62db84cdd187d07fcead3e124263))
* Runway sync ([6f6fd0b](https://github.com/flightstrips/FlightStrips/commit/6f6fd0b6a0f399bc883ea2c682bdcbe7aa7a5275))

## [0.6.0](https://github.com/flightstrips/FlightStrips/compare/plugin/v0.5.0...plugin/v0.6.0) (2026-03-12)


### Features

* include VFR/no-FP aircraft within 30NM in EuroScope sync ([11374f1](https://github.com/flightstrips/FlightStrips/commit/11374f13d9d3c556cb1dcde7d3aa4745380c5e9c))
* receive and apply backend sync event in EuroScope plugin ([c4d216e](https://github.com/flightstrips/FlightStrips/commit/c4d216ea278f178e26d0fe3e40797d1e28c891fb))
* Wait with connection and better UI ([6233d06](https://github.com/flightstrips/FlightStrips/commit/6233d06ed57bdef4ed9aacc1a75bbc84c4dcc587))


### Bug Fixes

* address post-032-044 review feedback ([cbf0714](https://github.com/flightstrips/FlightStrips/commit/cbf0714324b0263f76052d38d84e2984b6ebfdbf))
* correctly unload plugin ([2257f8b](https://github.com/flightstrips/FlightStrips/commit/2257f8bc726c7969835afd2f2761b0d42e03a859))
* move airport coordinates from hardcoded plugin map to config file ([91ec78d](https://github.com/flightstrips/FlightStrips/commit/91ec78d3183fb1f0f861e1d9decca3029d8e8d86))
* show update dialog before renaming plugin files; restore on failure ([28112a4](https://github.com/flightstrips/FlightStrips/commit/28112a4a96bd4a4fca56f39b3c1ca197b6e246d8))

## [0.5.0](https://github.com/flightstrips/FlightStrips/compare/plugin/v0.4.0...plugin/v0.5.0) (2026-03-08)


### Features

* Support assuming and transferring tags ([2cf5d1b](https://github.com/flightstrips/FlightStrips/commit/2cf5d1b2f9bcda87b16f933ae6e91988074e4574))


### Bug Fixes

* Set correct stand path ([7605f5c](https://github.com/flightstrips/FlightStrips/commit/7605f5c21b871f61df76ec779a8917dace34b271))

## [0.4.0](https://github.com/flightstrips/FlightStrips/compare/plugin/v0.3.0...plugin/v0.4.0) (2026-03-07)


### Features

* Allow config of stand file location ([#76](https://github.com/flightstrips/FlightStrips/issues/76)) ([bd74f4b](https://github.com/flightstrips/FlightStrips/commit/bd74f4b6c212510ab5afea27bc1770d359ef7061))
* Reduce the number of position updates being sent ([#74](https://github.com/flightstrips/FlightStrips/issues/74)) ([3227296](https://github.com/flightstrips/FlightStrips/commit/3227296079e3343fe954d7e89c4fb33345908929))


### Bug Fixes

* Fix altitudes not being sent correctly ([#77](https://github.com/flightstrips/FlightStrips/issues/77)) ([dff7374](https://github.com/flightstrips/FlightStrips/commit/dff73742fe6a7af0b37ea4e6a28bbf1c52e07068))

## [0.3.0](https://github.com/flightstrips/FlightStrips/compare/plugin/v0.2.1...plugin/v0.3.0) (2026-01-17)


### Features

* Add auto update of ES plugin ([#71](https://github.com/flightstrips/FlightStrips/issues/71)) ([c37e958](https://github.com/flightstrips/FlightStrips/commit/c37e9581f9a83221126f57d737ad6b025faece74))
* Introduce spdlog ([26d19e8](https://github.com/flightstrips/FlightStrips/commit/26d19e8e40ddffb98d5054525b25c45cdaea204c))


### Bug Fixes

* Catch exceptions to avoid crashes ([a17db86](https://github.com/flightstrips/FlightStrips/commit/a17db861472f45d604851006c42b7115f0e2a0f5))

## [0.2.1](https://github.com/flightstrips/FlightStrips/compare/plugin/v0.2.0...plugin/v0.2.1) (2025-12-27)


### Bug Fixes

* **plugin:** Only display UI when API is enabled ([0ad21ac](https://github.com/flightstrips/FlightStrips/commit/0ad21ac4c19a18670e63d3bcd1fede809e2805b6))

## [0.2.0](https://github.com/flightstrips/FlightStrips/compare/plugin/v0.1.0...plugin/v0.2.0) (2025-12-26)


### Features

* global release ([33b3d8e](https://github.com/flightstrips/FlightStrips/commit/33b3d8e73cc66f18b2aaba2e47756186625feeab))
