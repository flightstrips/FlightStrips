# Changelog

## [2.25.0](https://github.com/flightstrips/FlightStrips/compare/frontend/v2.24.0...frontend/v2.25.0) (2027-01-01)


### Features

* **playback:** play a session's radio audio in the web player ([#1662](https://github.com/flightstrips/FlightStrips/issues/1662)) ([7a47ee7](https://github.com/flightstrips/FlightStrips/commit/7a47ee7db90c334ebd6ae60675d44f7d528ba8d7))
* **playback:** upload radio audio when the controller chooses it ([#1663](https://github.com/flightstrips/FlightStrips/issues/1663)) ([5c42627](https://github.com/flightstrips/FlightStrips/commit/5c42627519c6ed0aa26d5ac408d0abeac9bbe261))

## [2.24.0](https://github.com/flightstrips/FlightStrips/compare/frontend/v2.23.2...frontend/v2.24.0) (2026-12-31)


### Features

* **playback:** show aircraft icons matching the filed type ([#1638](https://github.com/flightstrips/FlightStrips/issues/1638)) ([bcf8a66](https://github.com/flightstrips/FlightStrips/commit/bcf8a6642146d981c2f98a1d3a56c2c2f8a67434)), refs [#1637](https://github.com/flightstrips/FlightStrips/issues/1637)

## [2.23.2](https://github.com/flightstrips/FlightStrips/compare/frontend/v2.23.1...frontend/v2.23.2) (2026-12-29)


### Bug Fixes

* **navigation:** update Danish airport data to AIRAC 2613 ([#1621](https://github.com/flightstrips/FlightStrips/issues/1621)) ([4ddf04b](https://github.com/flightstrips/FlightStrips/commit/4ddf04bb3ba86d468b6890a1d00baf75b4ccab8d)), refs [#1613](https://github.com/flightstrips/FlightStrips/issues/1613)

## [2.23.1](https://github.com/flightstrips/FlightStrips/compare/frontend/v2.23.0...frontend/v2.23.1) (2026-12-26)


### Bug Fixes

* **aman:** show G00 when gain or loss rounds to zero ([#1597](https://github.com/flightstrips/FlightStrips/issues/1597)) ([f346f8d](https://github.com/flightstrips/FlightStrips/commit/f346f8dd4defc542fb728a4987818ace7ffc4a5a))

## [2.23.0](https://github.com/flightstrips/FlightStrips/compare/frontend/v2.22.0...frontend/v2.23.0) (2026-12-26)


### Features

* **aman:** let FMP adjust arrival spacing by wake category pair ([#1516](https://github.com/flightstrips/FlightStrips/issues/1516)) ([a67f3b9](https://github.com/flightstrips/FlightStrips/commit/a67f3b9037361c90ac8a4e8320eb279adc59a311)), refs [#1510](https://github.com/flightstrips/FlightStrips/issues/1510)
* **aman:** preview and publish moves from the main timeline ([#1514](https://github.com/flightstrips/FlightStrips/issues/1514)) ([031ea93](https://github.com/flightstrips/FlightStrips/commit/031ea93901ef2982a3a04fdec7cc51ddc975f9f3))
* **aman:** publish multiple runway sequence moves together ([#1518](https://github.com/flightstrips/FlightStrips/issues/1518)) ([1d0b625](https://github.com/flightstrips/FlightStrips/commit/1d0b625e4de538d911637211c727b44f3f96e637))
* **playback:** let every signed-in controller request session access ([#1567](https://github.com/flightstrips/FlightStrips/issues/1567)) ([10d2d23](https://github.com/flightstrips/FlightStrips/commit/10d2d23dd9e42f7d2f09b3e3c9cc177ffaf53175))
* **playback:** make server sessions and access requests easy to find ([#1569](https://github.com/flightstrips/FlightStrips/issues/1569)) ([c145390](https://github.com/flightstrips/FlightStrips/commit/c145390e85d8fc6ecc80ae5f27f271406b76988b))
* **playback:** remove recorded sessions after 365 days ([#1574](https://github.com/flightstrips/FlightStrips/issues/1574)) ([d961696](https://github.com/flightstrips/FlightStrips/commit/d9616964694cf203d6a93899567ec13d85c9f565))
* **playback:** show sign-in and the signed-in controller on the main screen ([#1568](https://github.com/flightstrips/FlightStrips/issues/1568)) ([3adcb66](https://github.com/flightstrips/FlightStrips/commit/3adcb66c4d100c95ad42d5b1d4b71341a1596b74))
* **playback:** time-limit access to other controllers' sessions ([#1566](https://github.com/flightstrips/FlightStrips/issues/1566)) ([4247d52](https://github.com/flightstrips/FlightStrips/commit/4247d5279b414c0d7efc500cae4b1b69e6ecf0ba))


### Bug Fixes

* **aman:** show accepted feeder EAT in the ACC sequence before clearance ([#1542](https://github.com/flightstrips/FlightStrips/issues/1542)) ([cbe4a1d](https://github.com/flightstrips/FlightStrips/commit/cbe4a1d4f3c892e9e936d343fa343789b062bb62))
* **strip:** hide the TWY placeholder when an inbound taxiway is shown ([#1583](https://github.com/flightstrips/FlightStrips/issues/1583)) ([e73ff5a](https://github.com/flightstrips/FlightStrips/commit/e73ff5a9be0851aa32d1153da4000784a1ec48de))
* **strip:** write the RADIS cleared altitude on the bottom row of every strip ([#1536](https://github.com/flightstrips/FlightStrips/issues/1536)) ([207c952](https://github.com/flightstrips/FlightStrips/commit/207c95252ab785762ef54c580ad97101b2e47654))
* **vacs:** show the call and settings buttons in the RADIS command bar ([#1573](https://github.com/flightstrips/FlightStrips/issues/1573)) ([096c3de](https://github.com/flightstrips/FlightStrips/commit/096c3de5d6dbc2362c8875bda5653bc94476ec52))

## [2.22.0](https://github.com/flightstrips/FlightStrips/compare/frontend/v2.21.0...frontend/v2.22.0) (2026-12-21)


### Features

* **aman:** browse and manage aircraft outside the timeline ([#1480](https://github.com/flightstrips/FlightStrips/issues/1480)) ([8a9b4de](https://github.com/flightstrips/FlightStrips/commit/8a9b4defc5f741205d0b4936c4be26b563561d45))
* **aman:** preview and insert a one-slot gap from the aircraft menu ([#1484](https://github.com/flightstrips/FlightStrips/issues/1484)) ([6c5794c](https://github.com/flightstrips/FlightStrips/commit/6c5794c286c9031af160df7497a62c7bf76bbb6a)), refs [#1471](https://github.com/flightstrips/FlightStrips/issues/1471)
* **aman:** review and manage runway capacity in one dialog ([#1481](https://github.com/flightstrips/FlightStrips/issues/1481)) ([9fef34b](https://github.com/flightstrips/FlightStrips/commit/9fef34b91f4dde7f08334b6af6a55b3093b955e5))


### Bug Fixes

* **aman:** retain feasible timing after insertion with basic estimates ([#1486](https://github.com/flightstrips/FlightStrips/issues/1486)) ([a41df28](https://github.com/flightstrips/FlightStrips/commit/a41df2827bd912445b436e4c7c8a40de0d1affab)), refs [#1474](https://github.com/flightstrips/FlightStrips/issues/1474)

## [2.21.0](https://github.com/flightstrips/FlightStrips/compare/frontend/v2.20.0...frontend/v2.21.0) (2026-12-21)


### Features

* **playback:** add a floating occupancy window over the map ([#1460](https://github.com/flightstrips/FlightStrips/issues/1460)) ([64effbe](https://github.com/flightstrips/FlightStrips/commit/64effbe6857b3674997455097a450222bd8fdb5f))
* **playback:** add a statistics view with controller position occupancy ([#1458](https://github.com/flightstrips/FlightStrips/issues/1458)) ([d364f61](https://github.com/flightstrips/FlightStrips/commit/d364f6107245db97d4fa1c8cd6da24d1ae513e0b))
* **playback:** calculate sector occupancy from VATGlasses and track ownership ([#1457](https://github.com/flightstrips/FlightStrips/issues/1457)) ([5c2626d](https://github.com/flightstrips/FlightStrips/commit/5c2626dd9510cf4e6f6604e93f40be4e4e76b4bf))
* **playback:** gather set-once viewer preferences in a Settings dialog ([#1464](https://github.com/flightstrips/FlightStrips/issues/1464)) ([a147d6c](https://github.com/flightstrips/FlightStrips/commit/a147d6c5e32dd810a42d95f12614d1f3cb5eb909))
* **playback:** let controllers drag an aircraft label beside its aircraft ([#1468](https://github.com/flightstrips/FlightStrips/issues/1468)) ([bc333ca](https://github.com/flightstrips/FlightStrips/commit/bc333ca7cf3efaaeb1f684f10ef0e4f31c72a846))
* **playback:** make the map toolbar's buttons show how they behave ([#1466](https://github.com/flightstrips/FlightStrips/issues/1466)) ([331f565](https://github.com/flightstrips/FlightStrips/commit/331f56553a62b6b2eb2445082bb99ced94019cc8))
* **playback:** show airport movements and operational rate in statistics ([#1459](https://github.com/flightstrips/FlightStrips/issues/1459)) ([cfad3ad](https://github.com/flightstrips/FlightStrips/commit/cfad3ada4a32674d17cdce21357d64026b392466))
* **playback:** show every map display option in the Layers menu ([#1465](https://github.com/flightstrips/FlightStrips/issues/1465)) ([e65b414](https://github.com/flightstrips/FlightStrips/commit/e65b414e534b437cdc1b965b6948271de5e7d054))

## [2.20.0](https://github.com/flightstrips/FlightStrips/compare/frontend/v2.19.0...frontend/v2.20.0) (2026-12-18)


### Features

* **aman:** send a planned EAT before a holding clearance ([#1415](https://github.com/flightstrips/FlightStrips/issues/1415)) ([eb54523](https://github.com/flightstrips/FlightStrips/commit/eb54523a9f43dd4dd90aa930728a494a2724f201))
* **pdc:** show PDC validations on the EST screen ([#1446](https://github.com/flightstrips/FlightStrips/issues/1446)) ([f4f7f87](https://github.com/flightstrips/FlightStrips/commit/f4f7f87e7ac7025fd6e6f1a48ef7714c7ec27fa8))
* **strip:** offer EKBI and EKYT levels in the RADIS altitude window ([#1443](https://github.com/flightstrips/FlightStrips/issues/1443)) ([d2c837f](https://github.com/flightstrips/FlightStrips/commit/d2c837f908f747aa454a602cad13fd6a9219ee6b))
* **strip:** show the owner in the SI box on split positions ([#1445](https://github.com/flightstrips/FlightStrips/issues/1445)) ([cbaad56](https://github.com/flightstrips/FlightStrips/commit/cbaad56d984c838ac12c7cb37347a0472f0f2ef1))


### Bug Fixes

* **aman:** publish EAT at the feeder fix ([#1406](https://github.com/flightstrips/FlightStrips/issues/1406)) ([ecd9dee](https://github.com/flightstrips/FlightStrips/commit/ecd9dee928e18063791d1c2c98ad6715c819bf6a))
* **clearance:** write the EKYT first route waypoint in the SID box when CLD is pressed ([#1427](https://github.com/flightstrips/FlightStrips/issues/1427)) ([88ce6f8](https://github.com/flightstrips/FlightStrips/commit/88ce6f84cd83dbe9e7316d7307606f3c77b462e7))
* **strip:** allow holding point V1 for the A388 ([#1430](https://github.com/flightstrips/FlightStrips/issues/1430)) ([c72e6e4](https://github.com/flightstrips/FlightStrips/commit/c72e6e45a68d3d8a148ad3c18fd1568638f4c7af))
* **strip:** block V2 for the A388 on the apron taxi map ([#1433](https://github.com/flightstrips/FlightStrips/issues/1433)) ([c70747f](https://github.com/flightstrips/FlightStrips/commit/c70747f781906a4872cb63b725f9e463656e2a1f))
* **strip:** keep the RADIS vertical box on the altitude in active bays ([#1425](https://github.com/flightstrips/FlightStrips/issues/1425)) ([a3f83f4](https://github.com/flightstrips/FlightStrips/commit/a3f83f4885b8084c0debe8aab75011a0769fdecc))

## [2.19.0](https://github.com/flightstrips/FlightStrips/compare/frontend/v2.18.0...frontend/v2.19.0) (2026-12-17)


### Features

* **strip:** align the RADIS passive split with the runway bay and size it by strip count ([#1395](https://github.com/flightstrips/FlightStrips/issues/1395)) ([57638ac](https://github.com/flightstrips/FlightStrips/commit/57638ac3ac9d635a62307d161f4d3fbdf15c7c92)), refs [#1393](https://github.com/flightstrips/FlightStrips/issues/1393)
* **strip:** request a generated squawk from the RADIS flight plan ([#1402](https://github.com/flightstrips/FlightStrips/issues/1402)) ([1819d0e](https://github.com/flightstrips/FlightStrips/commit/1819d0e9420b2cb7fd3e3c30505b6b9fb917e1ae))
* **strip:** split the RADIS ACTIVE bay into top-down and bottom-up sections ([#1400](https://github.com/flightstrips/FlightStrips/issues/1400)) ([64e6f0f](https://github.com/flightstrips/FlightStrips/commit/64e6f0f75a664274e1a5f33c231b7314afc8d8aa)), refs [#1394](https://github.com/flightstrips/FlightStrips/issues/1394)


### Bug Fixes

* **playback:** synchronize radar tag clearances with EuroScope assignments ([#1386](https://github.com/flightstrips/FlightStrips/issues/1386)) ([ec90282](https://github.com/flightstrips/FlightStrips/commit/ec902823bb881e72f161443830c6e5f451a47e56))

## [2.18.0](https://github.com/flightstrips/FlightStrips/compare/frontend/v2.17.0...frontend/v2.18.0) (2026-12-15)


### Features

* **playback:** approved reviewer access to other controllers' sessions ([#1375](https://github.com/flightstrips/FlightStrips/issues/1375)) ([dfb39f9](https://github.com/flightstrips/FlightStrips/commit/dfb39f9cda2f5957352da0b379ca872528c4f245))
* **playback:** follow a recording live while it is being captured ([#1376](https://github.com/flightstrips/FlightStrips/issues/1376)) ([71f8fb5](https://github.com/flightstrips/FlightStrips/commit/71f8fb5d07cd83fd8518dd4f2437414be7c2ad3f))
* **playback:** measure recording performance and usage in Grafana ([#1374](https://github.com/flightstrips/FlightStrips/issues/1374)) ([f65a065](https://github.com/flightstrips/FlightStrips/commit/f65a065016c45425fbefa5d8b38dfbd0033814f0))

## [2.17.0](https://github.com/flightstrips/FlightStrips/compare/frontend/v2.16.0...frontend/v2.17.0) (2026-12-15)


### Features

* **playback:** add the session player with private uploads ([#1367](https://github.com/flightstrips/FlightStrips/issues/1367)) ([8dcc9f2](https://github.com/flightstrips/FlightStrips/commit/8dcc9f260c2943343f75d2ba96335f2a56a43d8a))
* **playback:** replay strip boards alongside radar ([#1368](https://github.com/flightstrips/FlightStrips/issues/1368)) ([3cbfa4f](https://github.com/flightstrips/FlightStrips/commit/3cbfa4fea500eaf1a6a6c5611f8ba433ad9029f7))

## [2.16.0](https://github.com/flightstrips/FlightStrips/compare/frontend/v2.15.0...frontend/v2.16.0) (2026-12-14)


### Features

* **cdm:** exchange regional departure milestones and CTOTs with vIFF ([#1301](https://github.com/flightstrips/FlightStrips/issues/1301)) ([19b1fc5](https://github.com/flightstrips/FlightStrips/commit/19b1fc554fa7fcc4fa8666be87768d958c9accdc)), refs [#1340](https://github.com/flightstrips/FlightStrips/issues/1340)
* **clearance:** edit RADIS departure clearances in a dedicated window ([#1350](https://github.com/flightstrips/FlightStrips/issues/1350)) ([c49f291](https://github.com/flightstrips/FlightStrips/commit/c49f291011ba5dae4463b63d2397121d8939a2a4))
* **clearance:** select RADIS headings and departure points ([#1288](https://github.com/flightstrips/FlightStrips/issues/1288)) ([18c97bf](https://github.com/flightstrips/FlightStrips/commit/18c97bff681c8e4e81a15101b9ec2247ed3ce1c3)), refs [#1336](https://github.com/flightstrips/FlightStrips/issues/1336)
* **clearance:** synchronize RADIS departure clearances with EuroScope ([#1358](https://github.com/flightstrips/FlightStrips/issues/1358)) ([7e9b9d8](https://github.com/flightstrips/FlightStrips/commit/7e9b9d8a462d0fb01b75b93f7622cd43dcf5949f)), refs [#1338](https://github.com/flightstrips/FlightStrips/issues/1338)
* **stand:** add the EKBI stand assignment dialog ([#1284](https://github.com/flightstrips/FlightStrips/issues/1284)) ([0f0df25](https://github.com/flightstrips/FlightStrips/commit/0f0df258dc7ca3c3244a05770808d572c633adf2))
* **strip:** manage regional flights from RADIS bay headings ([#1356](https://github.com/flightstrips/FlightStrips/issues/1356)) ([e282f39](https://github.com/flightstrips/FlightStrips/commit/e282f3993250e1120e7754d82b5e28e1fa9d4972))
* **strip:** mark RADIS runway occupancy on request ([#1359](https://github.com/flightstrips/FlightStrips/issues/1359)) ([87716ce](https://github.com/flightstrips/FlightStrips/commit/87716ce4924ef1aa75910695ee64e7f6fc82aa8d)), refs [#1339](https://github.com/flightstrips/FlightStrips/issues/1339)
* **strip:** offer runway and taxi maps on regional RADIS strips ([#1352](https://github.com/flightstrips/FlightStrips/issues/1352)) ([cab7841](https://github.com/flightstrips/FlightStrips/commit/cab784176c9df4a8cdb0ac495d602207a32bbe70))
* **strip:** prefill RADIS endurance and persons on board ([#1357](https://github.com/flightstrips/FlightStrips/issues/1357)) ([197b2b0](https://github.com/flightstrips/FlightStrips/commit/197b2b0ec5f0f958934c849c602b9a3e3b4ee4f1)), refs [#1337](https://github.com/flightstrips/FlightStrips/issues/1337)
* **strip:** preview RADIS strip placement while dragging ([#1349](https://github.com/flightstrips/FlightStrips/issues/1349)) ([50c855f](https://github.com/flightstrips/FlightStrips/commit/50c855f6ff44669382555af054ea1d29789e6a4e))
* **strip:** show RADIS arrival plans and choose arrival points and approaches ([#1300](https://github.com/flightstrips/FlightStrips/issues/1300)) ([0995877](https://github.com/flightstrips/FlightStrips/commit/0995877977de69f868ad3336e97894be041733a7)), refs [#1341](https://github.com/flightstrips/FlightStrips/issues/1341)


### Bug Fixes

* **aman:** limit holding order to aircraft on the holding list ([#1326](https://github.com/flightstrips/FlightStrips/issues/1326)) ([e14df6b](https://github.com/flightstrips/FlightStrips/commit/e14df6b8da9f59ecdd8030ad72d3d8e1675b419e))
* **clearance:** check conflicts by physical runway ([#1311](https://github.com/flightstrips/FlightStrips/issues/1311)) ([f42143c](https://github.com/flightstrips/FlightStrips/commit/f42143c92cc2bc3838f5b8e3209558293767cadb))
* **strip:** open text pilot menus from EST start, push and taxi ([#1261](https://github.com/flightstrips/FlightStrips/issues/1261)) ([fe63879](https://github.com/flightstrips/FlightStrips/commit/fe638796cc6a4d51dfba9ea3d36572053b4d4cc9))
* **strip:** size RADIS strips like paper strips and add bay icons ([#1281](https://github.com/flightstrips/FlightStrips/issues/1281)) ([1b8cb37](https://github.com/flightstrips/FlightStrips/commit/1b8cb373f912136a4bea84c5a057bce78f0aad9e))

## [2.15.0](https://github.com/flightstrips/FlightStrips/compare/frontend/v2.14.0...frontend/v2.15.0) (2026-12-13)


### Features

* **aman:** send holding EAT to a controller callsign ([#1277](https://github.com/flightstrips/FlightStrips/issues/1277)) ([8b28594](https://github.com/flightstrips/FlightStrips/commit/8b28594d9ab3c1502a3dd549af93ed34cb8e5c14))
* **strip:** hide uncoordinated startup strips from apron while SEQ PLN is online ([#1271](https://github.com/flightstrips/FlightStrips/issues/1271)) ([2b44836](https://github.com/flightstrips/FlightStrips/commit/2b4483646671495a954e8bb243c980b5c2d47fe5))
* **strip:** show LCL MINI strips in compact bay form and list LCL HIDE arrivals ([#1270](https://github.com/flightstrips/FlightStrips/issues/1270)) ([207996d](https://github.com/flightstrips/FlightStrips/commit/207996d5ecfc5ce144a814c412a1a40ed83f2998))


### Bug Fixes

* **aman:** hide unreliable predictions and keep retained slots visible ([#1295](https://github.com/flightstrips/FlightStrips/issues/1295)) ([c4a638e](https://github.com/flightstrips/FlightStrips/commit/c4a638e1599cb65a616da62747e8daed2de8c712))
* **strip:** correct EKCH handoff routing ([#1299](https://github.com/flightstrips/FlightStrips/issues/1299)) ([c373773](https://github.com/flightstrips/FlightStrips/commit/c373773972d7ba79b206d753c2da2bddcc2a4e6a))
* **strip:** keep apron-routed strips coloured on apron layouts ([#1274](https://github.com/flightstrips/FlightStrips/issues/1274)) ([8dc6493](https://github.com/flightstrips/FlightStrips/commit/8dc649343b4732f41897e3d2e5238fe9e1cdcfa7))

## [2.14.0](https://github.com/flightstrips/FlightStrips/compare/frontend/v2.13.0...frontend/v2.14.0) (2026-12-09)


### Features

* **strip:** align RADIS board and dialogs with Figma ([#1175](https://github.com/flightstrips/FlightStrips/issues/1175)) ([6dd378f](https://github.com/flightstrips/FlightStrips/commit/6dd378f0de2289f749435e4b8b9f98f34f87bd3e))
* **strip:** apply confirmed regional RADIS rules and sector definitions ([#1100](https://github.com/flightstrips/FlightStrips/issues/1100)) ([efaf5f4](https://github.com/flightstrips/FlightStrips/commit/efaf5f487f9a0d25eb2d35b876c1f917e785c6b2))


### Bug Fixes

* **session:** coalesce weather refreshes and verify airport isolation ([#1091](https://github.com/flightstrips/FlightStrips/issues/1091)) ([0fb5e06](https://github.com/flightstrips/FlightStrips/commit/0fb5e06958691e1bc5399527564af85de768733d))
* **session:** configure regional airport eligibility and sector hints ([#1095](https://github.com/flightstrips/FlightStrips/issues/1095)) ([a066010](https://github.com/flightstrips/FlightStrips/commit/a066010161938f6b8d1e78ad92de201fd43ffa0f))

## [2.13.0](https://github.com/flightstrips/FlightStrips/compare/frontend/v2.12.1...frontend/v2.13.0) (2026-12-07)


### Features

* **clearance:** warn when the destination needs ATCC Malmo approval ([#1262](https://github.com/flightstrips/FlightStrips/issues/1262)) ([7bc42de](https://github.com/flightstrips/FlightStrips/commit/7bc42dec168f6be15e8c5e0103c21824dca60523))


### Bug Fixes

* **aman:** resolve TESPT arrivals and keep TMA promotion active ([#1244](https://github.com/flightstrips/FlightStrips/issues/1244)) ([5f62703](https://github.com/flightstrips/FlightStrips/commit/5f62703ee36439a9fa0e6d1202fc77b2aa85ee79))
* **aman:** show current projected routes in flight information ([#1256](https://github.com/flightstrips/FlightStrips/issues/1256)) ([3de6611](https://github.com/flightstrips/FlightStrips/commit/3de6611829805db4d0315333c3b6765522e7a499))
* **strip:** allow holding points A1 and E1 for A35K, B773 and B77W ([#1260](https://github.com/flightstrips/FlightStrips/issues/1260)) ([dd0c3bc](https://github.com/flightstrips/FlightStrips/commit/dd0c3bccf852221ef3374d23ae0066642f5024e3))
* **strip:** keep the DE-ICE A, B and V labels on one line ([#1263](https://github.com/flightstrips/FlightStrips/issues/1263)) ([cfea576](https://github.com/flightstrips/FlightStrips/commit/cfea576e1e01f4eeaa1f3118547f7d1f20dbff01))

## [2.12.1](https://github.com/flightstrips/FlightStrips/compare/frontend/v2.12.0...frontend/v2.12.1) (2026-11-30)


### Bug Fixes

* **aman:** update EKCH to AIRAC 2612 ([#1242](https://github.com/flightstrips/FlightStrips/issues/1242)) ([7cbda29](https://github.com/flightstrips/FlightStrips/commit/7cbda296fbbb80fcdf1315bf2ded04c4408ffaf0))

## [2.12.0](https://github.com/flightstrips/FlightStrips/compare/frontend/v2.11.1...frontend/v2.12.0) (2026-11-29)


### Features

* **aman:** add FORCE FMP and let controllers sequence their STAR families ([#1210](https://github.com/flightstrips/FlightStrips/issues/1210)) ([ecc67cb](https://github.com/flightstrips/FlightStrips/commit/ecc67cbaed38378dd6a2d2abac2b06dba16ee4d8))

## [2.11.1](https://github.com/flightstrips/FlightStrips/compare/frontend/v2.11.0...frontend/v2.11.1) (2026-11-24)


### Bug Fixes

* **cdm:** limit inbound CTOT status to the AMAN CTOT tab ([#1223](https://github.com/flightstrips/FlightStrips/issues/1223)) ([6ea37f8](https://github.com/flightstrips/FlightStrips/commit/6ea37f80753c36ef6d475d42046a223de748e876))
* **clearance:** correct text climb and pushback QNH ([#1225](https://github.com/flightstrips/FlightStrips/issues/1225)) ([79387f4](https://github.com/flightstrips/FlightStrips/commit/79387f4eec2b3277de561348e738170f1a598a52))
* **strip:** allow assumption of locked unowned strips ([#1224](https://github.com/flightstrips/FlightStrips/issues/1224)) ([14b95df](https://github.com/flightstrips/FlightStrips/commit/14b95dfd25a95cf3dc49a806ff4b10c3f7c9bdd6))
* **strip:** remove blue runway highlight for arrivals in RWY DEP ([#1222](https://github.com/flightstrips/FlightStrips/issues/1222)) ([ec2c0ae](https://github.com/flightstrips/FlightStrips/commit/ec2c0aee88c528008fcf1c9fafc7fbe7614f8a33))
* **strip:** restore taxiway and holding point coordination ([#1218](https://github.com/flightstrips/FlightStrips/issues/1218)) ([4e7a602](https://github.com/flightstrips/FlightStrips/commit/4e7a602230c948c7bf701c4a28c75eb33e624f39))
* **strip:** skip pilot text for release point coordination ([#1219](https://github.com/flightstrips/FlightStrips/issues/1219)) ([b99a5b5](https://github.com/flightstrips/FlightStrips/commit/b99a5b5af374ade1fc38bac04a7bcb020f4f146d))

## [2.11.0](https://github.com/flightstrips/FlightStrips/compare/frontend/v2.10.0...frontend/v2.11.0) (2026-11-24)


### Features

* **cdm:** show DONE on strips once the de-ice platform is acknowledged ([#1215](https://github.com/flightstrips/FlightStrips/issues/1215)) ([55467a7](https://github.com/flightstrips/FlightStrips/commit/55467a7b7b2fb876b398098a9062f11b16dd012e))

## [2.10.0](https://github.com/flightstrips/FlightStrips/compare/frontend/v2.9.2...frontend/v2.10.0) (2026-11-22)


### Features

* **aman:** refine timeline scrolling, flight menus and cleared flight levels ([#1198](https://github.com/flightstrips/FlightStrips/issues/1198)) ([2de7ef4](https://github.com/flightstrips/FlightStrips/commit/2de7ef46b6e753630a592a5d3e5dcdb1f7b7e730))


### Bug Fixes

* **aman:** give stand assignments an arrival ETA and keep estimated stands stable ([#1200](https://github.com/flightstrips/FlightStrips/issues/1200)) ([daf6639](https://github.com/flightstrips/FlightStrips/commit/daf66397398f1947bf2d584097836cc1ece2d872))

## [2.9.2](https://github.com/flightstrips/FlightStrips/compare/frontend/v2.9.1...frontend/v2.9.2) (2026-11-19)


### Bug Fixes

* **aman:** clarify unavailable holding sequence times ([#1176](https://github.com/flightstrips/FlightStrips/issues/1176)) ([e69e6f7](https://github.com/flightstrips/FlightStrips/commit/e69e6f745e868056dfd37b883b00b38b40e21df1))
* **aman:** explain why aircraft swaps are unavailable ([#1178](https://github.com/flightstrips/FlightStrips/issues/1178)) ([320ce2c](https://github.com/flightstrips/FlightStrips/commit/320ce2c98544feea6abf802dbb9cfdaf910134e8))
* **aman:** make the excluded flight list scrollable ([#1177](https://github.com/flightstrips/FlightStrips/issues/1177)) ([5071e7f](https://github.com/flightstrips/FlightStrips/commit/5071e7f6a1b11e83090038f1507f46146ce3d030))
* **aman:** preserve TMA promotion during ETA smoothing ([#1179](https://github.com/flightstrips/FlightStrips/issues/1179)) ([22e64cf](https://github.com/flightstrips/FlightStrips/commit/22e64cf789e2d10126086bc08d2a387267970395))
* **aman:** recover landed flights after reconnect ([#1180](https://github.com/flightstrips/FlightStrips/issues/1180)) ([8cba945](https://github.com/flightstrips/FlightStrips/commit/8cba94570af05db179d4e524c152600e6aa25328))
* **aman:** require airborne evidence and preserve STAR interleaving ([#1181](https://github.com/flightstrips/FlightStrips/issues/1181)) ([3474b73](https://github.com/flightstrips/FlightStrips/commit/3474b73e3dc2c5f340c189e77de15d47ffce57a9))
* **strip:** preserve manual callsign contrast without tag requests ([#1194](https://github.com/flightstrips/FlightStrips/issues/1194)) ([aaa17bb](https://github.com/flightstrips/FlightStrips/commit/aaa17bbf1f70eb830d8194ec805d090bcdabae37))
* **strip:** recover rejected actions without resetting the board ([#1186](https://github.com/flightstrips/FlightStrips/issues/1186)) ([9a260bf](https://github.com/flightstrips/FlightStrips/commit/9a260bfe4aeac696693d22d379b90f21aa9ca08d))
* **websocket:** recover stalled connections and preserve board state ([#1189](https://github.com/flightstrips/FlightStrips/issues/1189)) ([2148642](https://github.com/flightstrips/FlightStrips/commit/2148642a8790219fd2e3ee399512fbf7e0db4f11))

## [2.9.1](https://github.com/flightstrips/FlightStrips/compare/frontend/v2.9.0...frontend/v2.9.1) (2026-11-15)


### Bug Fixes

* **strip:** prevent automatic keyboard opening in selection dialogs ([#1167](https://github.com/flightstrips/FlightStrips/issues/1167)) ([7256015](https://github.com/flightstrips/FlightStrips/commit/72560153d6ef640a6af0eaf43b4c7932ae061172))
* **vacs:** relay browser controls through the selected plugin ([#1168](https://github.com/flightstrips/FlightStrips/issues/1168)) ([efad871](https://github.com/flightstrips/FlightStrips/commit/efad8711f8904e473267c572f82bb5f8001a9d96))

## [2.9.0](https://github.com/flightstrips/FlightStrips/compare/frontend/v2.8.0...frontend/v2.9.0) (2026-11-15)


### Features

* add map restrictions and message acknowledgements ([#1102](https://github.com/flightstrips/FlightStrips/issues/1102)) ([a0b5e71](https://github.com/flightstrips/FlightStrips/commit/a0b5e71e26bff0374c79b46bb0cab9891630252c))
* **aman:** add resilient estimates and STAR-aware insertion ([#1151](https://github.com/flightstrips/FlightStrips/issues/1151)) ([b53eb1b](https://github.com/flightstrips/FlightStrips/commit/b53eb1b89d1b883d4f613161b036562cfe4cbdea))
* **aman:** synchronize aircraft selection from EuroScope ([#1141](https://github.com/flightstrips/FlightStrips/issues/1141)) ([128322a](https://github.com/flightstrips/FlightStrips/commit/128322aa2e91bf6c62784bf78bedaf72c1109b50))
* **ekch:** expire stand arrivals and add apron crossing controls ([#1129](https://github.com/flightstrips/FlightStrips/issues/1129)) ([357a61a](https://github.com/flightstrips/FlightStrips/commit/357a61af449611ac27a1a0705b71f1a2e9bda487))
* **stand:** block unavailable arrival stands ([#1132](https://github.com/flightstrips/FlightStrips/issues/1132)) ([71cb07a](https://github.com/flightstrips/FlightStrips/commit/71cb07ad1e6f66ee640b573fa99877c5da9b29f2))


### Bug Fixes

* **aman:** exclude planned approach absorption from gain-loss guidance ([#1161](https://github.com/flightstrips/FlightStrips/issues/1161)) ([bbe9c34](https://github.com/flightstrips/FlightStrips/commit/bbe9c34e0cff749f3cf3d105c45d275d88b179e8))
* **aman:** make basic estimate indicators less intrusive ([#1154](https://github.com/flightstrips/FlightStrips/issues/1154)) ([6b414ee](https://github.com/flightstrips/FlightStrips/commit/6b414eeb9eac551a36a1980a4d294b09eec11a7c))
* **aman:** preserve same-STAR order and allow superstable swaps ([#1153](https://github.com/flightstrips/FlightStrips/issues/1153)) ([c878f98](https://github.com/flightstrips/FlightStrips/commit/c878f9827f041d03cc0c3e1b34e234fcdb0acb83))
* **aman:** remove technical estimate reason tooltip ([#1157](https://github.com/flightstrips/FlightStrips/issues/1157)) ([484da26](https://github.com/flightstrips/FlightStrips/commit/484da26162eef917f624b29e9a4861ae34e1c46d))
* **aman:** stabilize early TMA release forecasts ([#1163](https://github.com/flightstrips/FlightStrips/issues/1163)) ([e761afc](https://github.com/flightstrips/FlightStrips/commit/e761afcac89eeae2fe25fddfa60a31c5f5dc4236))
* preserve analytics opt-out and controller ACC defaults ([#1156](https://github.com/flightstrips/FlightStrips/issues/1156)) ([131bf20](https://github.com/flightstrips/FlightStrips/commit/131bf20975cf16e35cbf3950f6cb4e051200dc50))
* **session:** handle stale and withdrawn airport sessions ([#1159](https://github.com/flightstrips/FlightStrips/issues/1159)) ([d5fce81](https://github.com/flightstrips/FlightStrips/commit/d5fce813ef8a9d9fa7d456e88a96e5c03eb448b1))
* **session:** recover stalled startup and reconnects ([#1162](https://github.com/flightstrips/FlightStrips/issues/1162)) ([a502230](https://github.com/flightstrips/FlightStrips/commit/a5022304a225feb95159ca9d6d8d9b4ccba296d4))

## [2.8.0](https://github.com/flightstrips/FlightStrips/compare/frontend/v2.7.2...frontend/v2.8.0) (2026-11-10)


### Features

* **analytics:** add opt-in PostHog error tracking and session replay ([#954](https://github.com/flightstrips/FlightStrips/issues/954)) ([74c6452](https://github.com/flightstrips/FlightStrips/commit/74c64522b9688bc254bac85689706ea9093c9d59))


### Bug Fixes

* **aman:** align guidance colours with prediction freshness ([#1125](https://github.com/flightstrips/FlightStrips/issues/1125)) ([986f667](https://github.com/flightstrips/FlightStrips/commit/986f667f30e91d0601671f00dc919275faefd4d2))
* **aman:** rebuild arrival sequences from scratch ([#1121](https://github.com/flightstrips/FlightStrips/issues/1121)) ([97cc35f](https://github.com/flightstrips/FlightStrips/commit/97cc35fccb98600cc220dd25e044d28b59b319f2))
* **aman:** restore network arrivals after EuroScope withdrawal ([#1122](https://github.com/flightstrips/FlightStrips/issues/1122)) ([f8f65a3](https://github.com/flightstrips/FlightStrips/commit/f8f65a3136bc418bf37fdd1388f016879f55540d))
* **efb:** fit dashboard to the visible viewport ([#1130](https://github.com/flightstrips/FlightStrips/issues/1130)) ([07a40e1](https://github.com/flightstrips/FlightStrips/commit/07a40e16143cf9dd59bd315f454681668302fb02))

## [2.7.2](https://github.com/flightstrips/FlightStrips/compare/frontend/v2.7.1...frontend/v2.7.2) (2026-11-09)


### Bug Fixes

* **vacs:** log the version once without requiring a specific release ([#1107](https://github.com/flightstrips/FlightStrips/issues/1107)) ([ea97b42](https://github.com/flightstrips/FlightStrips/commit/ea97b42ad6ef3a21dfbdb849f523d2e462012bb8))

## [2.7.1](https://github.com/flightstrips/FlightStrips/compare/frontend/v2.7.0...frontend/v2.7.1) (2026-11-08)


### Bug Fixes

* **stand:** refine departure release and EST display ([#1104](https://github.com/flightstrips/FlightStrips/issues/1104)) ([19e0ff9](https://github.com/flightstrips/FlightStrips/commit/19e0ff988ac21031f943bfa207af0edcaba20805))

## [2.7.0](https://github.com/flightstrips/FlightStrips/compare/frontend/v2.6.0...frontend/v2.7.0) (2026-11-06)


### Features

* **clearance:** bind text pilot inputs and share backend weather ([#1067](https://github.com/flightstrips/FlightStrips/issues/1067)) ([b5617d5](https://github.com/flightstrips/FlightStrips/commit/b5617d5c8ab7d9bb347e8157515cc3d7277c4154))
* improve pilot EFB clearance and timing workflows ([#1058](https://github.com/flightstrips/FlightStrips/issues/1058)) ([f474c9f](https://github.com/flightstrips/FlightStrips/commit/f474c9f2478ec29deff5e650b5a955f19171d8e9))
* **session:** discover authorized boards and own instances ([#1060](https://github.com/flightstrips/FlightStrips/issues/1060)) ([f536f19](https://github.com/flightstrips/FlightStrips/commit/f536f19b9bcff020717b09678126d127bb2492f3))
* **session:** select and switch airport boards independently per tab ([#1063](https://github.com/flightstrips/FlightStrips/issues/1063)) ([acbd98b](https://github.com/flightstrips/FlightStrips/commit/acbd98b8b01bde75838371f448d8f58b76c2a3e3))
* **strip:** add local RADIS strips and connected-flight FIND ([#1086](https://github.com/flightstrips/FlightStrips/issues/1086)) ([fa325fa](https://github.com/flightstrips/FlightStrips/commit/fa325faebbf8cb883e94c0526fb7a0ac53cdd96e))
* **strip:** integrate RADIS controls into the host board ([#1085](https://github.com/flightstrips/FlightStrips/issues/1085)) ([7e65cdf](https://github.com/flightstrips/FlightStrips/commit/7e65cdf06a1c19d2677aecafe4bfb893e799b4b3))
* **strip:** integrate RADIS services and validate airport sessions ([#1088](https://github.com/flightstrips/FlightStrips/issues/1088)) ([f0eca11](https://github.com/flightstrips/FlightStrips/commit/f0eca1155c39aff5497e794b9f8ac851ff075469))
* **strip:** retain RADIS removal state and restore airport strips ([#1087](https://github.com/flightstrips/FlightStrips/issues/1087)) ([6faebfd](https://github.com/flightstrips/FlightStrips/commit/6faebfd725c351c7884504ce5bebfb5115cd630b))
* **websocket:** authorize exact board subscriptions and action bindings ([#1066](https://github.com/flightstrips/FlightStrips/issues/1066)) ([9b36cb1](https://github.com/flightstrips/FlightStrips/commit/9b36cb1bbe12cb08dcacf202253e3bd86ac8a386))


### Bug Fixes

* **aman:** clear former slots from timelines after expedite ([#1082](https://github.com/flightstrips/FlightStrips/issues/1082)) ([c4a880a](https://github.com/flightstrips/FlightStrips/commit/c4a880a8c9b19e9298d05ab2175c991bdf0afda1))
* **aman:** correct gap insertion and removal ([#1084](https://github.com/flightstrips/FlightStrips/issues/1084)) ([4a4189a](https://github.com/flightstrips/FlightStrips/commit/4a4189a4625ccbdf435a32b6064c26aaacac581e))
* **aman:** enlarge timeline STAR labels and clocks ([#1032](https://github.com/flightstrips/FlightStrips/issues/1032)) ([d8f23e0](https://github.com/flightstrips/FlightStrips/commit/d8f23e0eb14053a273abf3d466bcd10f9f1de017))
* **aman:** preserve forecasts across existing spacing conflicts ([#1031](https://github.com/flightstrips/FlightStrips/issues/1031)) ([ce8edb3](https://github.com/flightstrips/FlightStrips/commit/ce8edb347d0445698b395f166eef94e4a8417c7b))
* **aman:** refresh STAR forecasts after runway changes ([#1034](https://github.com/flightstrips/FlightStrips/issues/1034)) ([4db9cef](https://github.com/flightstrips/FlightStrips/commit/4db9cef2a968ea7cc02bee4a391e1abdef9eaade))
* **session:** retain scoped read-only boards and reject stale work ([#1069](https://github.com/flightstrips/FlightStrips/issues/1069)) ([edf513f](https://github.com/flightstrips/FlightStrips/commit/edf513f6e4140ba1b85d1a48c43d7513b5e0e0f0))

## [2.6.0](https://github.com/flightstrips/FlightStrips/compare/frontend/v2.5.2...frontend/v2.6.0) (2026-11-01)


### Features

* **aman:** add CTOT overview, non-compliance list and STAR overload warning ([#962](https://github.com/flightstrips/FlightStrips/issues/962)) ([3451c71](https://github.com/flightstrips/FlightStrips/commit/3451c7167979220e72ae81c3228bae20f3900eb5))
* **strip:** add APRON ARR messages and fix runway moves ([#963](https://github.com/flightstrips/FlightStrips/issues/963)) ([61042d3](https://github.com/flightstrips/FlightStrips/commit/61042d37156d4ee366d0f9d906d9e739d5811fcc))

## [2.5.2](https://github.com/flightstrips/FlightStrips/compare/frontend/v2.5.1...frontend/v2.5.2) (2026-10-29)


### Bug Fixes

* **aman:** update EKCH arrivals for AIRAC 2611 ([#955](https://github.com/flightstrips/FlightStrips/issues/955)) ([42290a3](https://github.com/flightstrips/FlightStrips/commit/42290a39e2e1d1734445bd471db06c8be476c00b))

## [2.5.1](https://github.com/flightstrips/FlightStrips/compare/frontend/v2.5.0...frontend/v2.5.1) (2026-10-27)


### Bug Fixes

* **aman:** isolate degraded aircraft and preserve arrival guidance ([#950](https://github.com/flightstrips/FlightStrips/issues/950)) ([b955150](https://github.com/flightstrips/FlightStrips/commit/b955150bd7599e4345d8b950215ddcb76a0f8398))
* **strip:** enforce reorder ownership with shared browser coverage ([#951](https://github.com/flightstrips/FlightStrips/issues/951)) ([2241ffb](https://github.com/flightstrips/FlightStrips/commit/2241ffb7f3fd68bfe62dc7305dcb70060a2814d0))

## [2.5.0](https://github.com/flightstrips/FlightStrips/compare/frontend/v2.4.1...frontend/v2.5.0) (2026-10-25)


### Features

* **aman:** allow swapping aircraft within a STAR sequence ([#936](https://github.com/flightstrips/FlightStrips/issues/936)) ([c391619](https://github.com/flightstrips/FlightStrips/commit/c391619e424ceb8ba7953acdc7e592b3dd9b0ac0))


### Bug Fixes

* **aman:** align flight information and expose holding EAT ([#940](https://github.com/flightstrips/FlightStrips/issues/940)) ([16f522b](https://github.com/flightstrips/FlightStrips/commit/16f522b942ca3b30f2825b1271888cbd788ece8b))
* **aman:** match holding graphs to the design ([#937](https://github.com/flightstrips/FlightStrips/issues/937)) ([05b16c7](https://github.com/flightstrips/FlightStrips/commit/05b16c7cc7fbc5a258d057ba19a0242d75a60d47))
* **aman:** match inserted gap markers to the design ([#938](https://github.com/flightstrips/FlightStrips/issues/938)) ([384251f](https://github.com/flightstrips/FlightStrips/commit/384251fadd10152637b4b9ce103c11de5f237385))
* **cdm:** flag only departures more than ten minutes early ([#946](https://github.com/flightstrips/FlightStrips/issues/946)) ([5820473](https://github.com/flightstrips/FlightStrips/commit/58204733a2d0b1166c1a48ed8ebcc0ec79f26818))
* **strip:** apply TOBT timing and transfer acceptance rules ([#947](https://github.com/flightstrips/FlightStrips/issues/947)) ([82e3de9](https://github.com/flightstrips/FlightStrips/commit/82e3de9d20efa794c492e2a1afe4c72fb581aa52))
* **vacs:** clear outgoing call state after cancelling ([#945](https://github.com/flightstrips/FlightStrips/issues/945)) ([d55f5a6](https://github.com/flightstrips/FlightStrips/commit/d55f5a6263a85be242320d11ada11a780133b9fe)), closes [#526](https://github.com/flightstrips/FlightStrips/issues/526)

## [2.4.1](https://github.com/flightstrips/FlightStrips/compare/frontend/v2.4.0...frontend/v2.4.1) (2026-10-19)


### Bug Fixes

* **aman:** recover stalled predictions and accept fresh positions ([#931](https://github.com/flightstrips/FlightStrips/issues/931)) ([74bb5dc](https://github.com/flightstrips/FlightStrips/commit/74bb5dcbde1e1f94c8839921b3178ed90414bbf8))

## [2.4.0](https://github.com/flightstrips/FlightStrips/compare/frontend/v2.3.0...frontend/v2.4.0) (2026-10-18)


### Features

* **aman:** add adaptive approach releases and FMP expedite ([#912](https://github.com/flightstrips/FlightStrips/issues/912)) ([603c8c7](https://github.com/flightstrips/FlightStrips/commit/603c8c7f05250fd3c1d416827c64340d03ed11d1))
* **aman:** rebuild arrival timings and holding release order ([#919](https://github.com/flightstrips/FlightStrips/issues/919)) ([98dfbd0](https://github.com/flightstrips/FlightStrips/commit/98dfbd0e15182b13e8887550bebf8ce71e6dad20))
* **cdm:** flag inbound CTOT nonconformance ([#917](https://github.com/flightstrips/FlightStrips/issues/917)) ([03586eb](https://github.com/flightstrips/FlightStrips/commit/03586eb8be5809017dc97c5dca66ba9a0cff450c))
* **efb:** launch live pilot EFB with expected arrival guidance ([#911](https://github.com/flightstrips/FlightStrips/issues/911)) ([85f3257](https://github.com/flightstrips/FlightStrips/commit/85f3257b0cd9d9573938a9170a713b2aaac7f908))
* **session:** show the FS master across controller interfaces ([#918](https://github.com/flightstrips/FlightStrips/issues/918)) ([52fbeac](https://github.com/flightstrips/FlightStrips/commit/52fbeacc85ee96f67d503871facd6ae49d1eecf1))
* **strip:** add text-pilot messaging workflows ([#907](https://github.com/flightstrips/FlightStrips/issues/907)) ([b809cea](https://github.com/flightstrips/FlightStrips/commit/b809cea428ce2f014e8b1012a6abdabe9b09e397))
* **strip:** allow local MRK marking in SEQ PLN ([#900](https://github.com/flightstrips/FlightStrips/issues/900)) ([d94fe0e](https://github.com/flightstrips/FlightStrips/commit/d94fe0e0b0f8d98e4764aae7482ddc97a2a267c0))
* **strip:** refine controller workflows and departure controls ([#885](https://github.com/flightstrips/FlightStrips/issues/885)) ([b33f1ad](https://github.com/flightstrips/FlightStrips/commit/b33f1ad33f6985c0b61325535b1a28ebeaf4b0e9))


### Bug Fixes

* **strip:** refine scope controls and landing clearance interactions ([#896](https://github.com/flightstrips/FlightStrips/issues/896)) ([b3c8fa9](https://github.com/flightstrips/FlightStrips/commit/b3c8fa95f60f602c3ebff661a410d7d966a9db6d))

## [2.3.0](https://github.com/flightstrips/FlightStrips/compare/frontend/v2.2.0...frontend/v2.3.0) (2026-10-09)


### Features

* add SEQ PLN scope ([#860](https://github.com/flightstrips/FlightStrips/issues/860)) ([df1af26](https://github.com/flightstrips/FlightStrips/commit/df1af263401b3e093003bcfa18e4c7fcd97b71c7))
* **aman:** add traffic prediction legend ([#846](https://github.com/flightstrips/FlightStrips/issues/846)) ([710f924](https://github.com/flightstrips/FlightStrips/commit/710f924e0603e6b17d5751306f9eb04d491ed5a0))
* **cdm:** add de-icing workflow and controller UI polish ([#858](https://github.com/flightstrips/FlightStrips/issues/858)) ([9373bb3](https://github.com/flightstrips/FlightStrips/commit/9373bb3ef2512ffb60d17f01cc018ff52d88072e))
* **strip:** add arrival stand assignment menu and beveled dialog controls ([#859](https://github.com/flightstrips/FlightStrips/issues/859)) ([5762711](https://github.com/flightstrips/FlightStrips/commit/576271103f9fd1d990e60f52ef61939a0181f7fb))
* **strip:** restyle bays, strips and dialogs with bevelled look ([#857](https://github.com/flightstrips/FlightStrips/issues/857)) ([117c7eb](https://github.com/flightstrips/FlightStrips/commit/117c7ebd0d47eb7151a722d4e1f4e17e5e520c4c))


### Bug Fixes

* **aman:** handle STAR changes, diversions, and session exclusions ([#855](https://github.com/flightstrips/FlightStrips/issues/855)) ([0a4526e](https://github.com/flightstrips/FlightStrips/commit/0a4526eca304112b843c3ab60d0ab17ddf06aab7))
* **aman:** open the flight menu from holding entries ([#848](https://github.com/flightstrips/FlightStrips/issues/848)) ([6cf0d8f](https://github.com/flightstrips/FlightStrips/commit/6cf0d8f9d79a30b3b0d806e9616fd189034a4e8a))
* **aman:** replace key-required basemap with OpenStreetMap ([#856](https://github.com/flightstrips/FlightStrips/issues/856)) ([7229e1b](https://github.com/flightstrips/FlightStrips/commit/7229e1bae737cf62092b3487529746039c82e48d))
* **strip:** sort clearance and startup bays by TSAT ([#882](https://github.com/flightstrips/FlightStrips/issues/882)) ([1b5a128](https://github.com/flightstrips/FlightStrips/commit/1b5a128350d4d9ce217e308c3131d615203da829))

## [2.2.0](https://github.com/flightstrips/FlightStrips/compare/frontend/v2.1.1...frontend/v2.2.0) (2026-10-05)


### Features

* **aman:** add FMP control for EuroScope EAT writeback ([#843](https://github.com/flightstrips/FlightStrips/issues/843)) ([de08cbb](https://github.com/flightstrips/FlightStrips/commit/de08cbb8eab6c7af9c339c4233c3fd565b805e6a))


### Bug Fixes

* **aman:** align flight information with the design and timing data ([#845](https://github.com/flightstrips/FlightStrips/issues/845)) ([108cce9](https://github.com/flightstrips/FlightStrips/commit/108cce9cb081437fa1f47cf5408db8d0b8809a2c))

## [2.1.1](https://github.com/flightstrips/FlightStrips/compare/frontend/v2.1.0...frontend/v2.1.1) (2026-10-04)


### Bug Fixes

* **aman:** stabilize arrival guidance and isolate session queues ([#842](https://github.com/flightstrips/FlightStrips/issues/842)) ([6935e16](https://github.com/flightstrips/FlightStrips/commit/6935e16a9931e00c14c6c5249a6e7731e26dc73e))

## [2.1.0](https://github.com/flightstrips/FlightStrips/compare/frontend/v2.0.0...frontend/v2.1.0) (2026-10-04)


### Features

* redesign public site navigation, footer and pages ([#818](https://github.com/flightstrips/FlightStrips/issues/818)) ([6e08da4](https://github.com/flightstrips/FlightStrips/commit/6e08da4e6709046bec8e0641e53ab3fe714ea5f7))


### Bug Fixes

* **aman:** estimate airborne traffic from fresh position ([#792](https://github.com/flightstrips/FlightStrips/issues/792)) ([e4b17b2](https://github.com/flightstrips/FlightStrips/commit/e4b17b252b6c058340497a44932421be2848ea89))
* **aman:** retain session timing and restore holding updates ([#838](https://github.com/flightstrips/FlightStrips/issues/838)) ([718ceb9](https://github.com/flightstrips/FlightStrips/commit/718ceb9eb571b146bcd99e4f75c87b08ad0b351e))

## [2.0.0](https://github.com/flightstrips/FlightStrips/compare/frontend/v1.6.0...frontend/v2.0.0) (2026-09-28)


### ⚠ BREAKING CHANGES

* **aman:** Existing persisted AMAN sessions are cleared because generated flight identities and CID-backed projections are no longer supported.

### Features

* **aman:** use callsigns for EuroScope-only operation ([#780](https://github.com/flightstrips/FlightStrips/issues/780)) ([3172fb0](https://github.com/flightstrips/FlightStrips/commit/3172fb090bf17e5c102de98760ef043087819df2))
* **cdm:** apply issue 779 timing and vIFF updates ([#785](https://github.com/flightstrips/FlightStrips/issues/785)) ([f5af428](https://github.com/flightstrips/FlightStrips/commit/f5af428a5a5ddb8cf73e4d3739e9a434e055aca9))
* **strip:** add apron memory aids and taxi presets ([#786](https://github.com/flightstrips/FlightStrips/issues/786)) ([4b868d3](https://github.com/flightstrips/FlightStrips/commit/4b868d324d7a8fb3534d6d54e9b8a9422e2ad065))
* **strip:** restore tactical runway timers and square SI cells ([#787](https://github.com/flightstrips/FlightStrips/issues/787)) ([1aa62e8](https://github.com/flightstrips/FlightStrips/commit/1aa62e8b2c77045836108a4c77473877227d5f9b))


### Bug Fixes

* **websocket:** batch positions without blocking strip operations ([#775](https://github.com/flightstrips/FlightStrips/issues/775)) ([1099c6b](https://github.com/flightstrips/FlightStrips/commit/1099c6bb4d108976d4b35a08abb62f0fde939cad))

## [1.6.0](https://github.com/flightstrips/FlightStrips/compare/frontend/v1.5.0...frontend/v1.6.0) (2026-09-21)


### Features

* **aman:** match flight detail design ([#773](https://github.com/flightstrips/FlightStrips/issues/773)) ([7f05550](https://github.com/flightstrips/FlightStrips/commit/7f05550857eb01deb5fcbd64fe3159ebcbadc2d4))


### Bug Fixes

* **aman:** use live prediction for gain-loss guidance ([#772](https://github.com/flightstrips/FlightStrips/issues/772)) ([558d08a](https://github.com/flightstrips/FlightStrips/commit/558d08a94a5348d40eb6348960478ec53a8908dc))

## [1.5.0](https://github.com/flightstrips/FlightStrips/compare/frontend/v1.4.1...frontend/v1.5.0) (2026-09-14)


### Features

* **aman:** expose view in production ([#733](https://github.com/flightstrips/FlightStrips/issues/733)) ([d0fa3f2](https://github.com/flightstrips/FlightStrips/commit/d0fa3f2bcd7fa726d525cdc6f6e02cd9dde74bf9))

## [1.4.1](https://github.com/flightstrips/FlightStrips/compare/frontend/v1.4.0...frontend/v1.4.1) (2026-09-14)


### Bug Fixes

* **aman:** align timeline gaps and target details ([#731](https://github.com/flightstrips/FlightStrips/issues/731)) ([a1a96f3](https://github.com/flightstrips/FlightStrips/commit/a1a96f3e46af8a6f81d1e9b7e60447e229808cfe))
* **aman:** handle incompatible flights during runway changes ([#730](https://github.com/flightstrips/FlightStrips/issues/730)) ([f27ec90](https://github.com/flightstrips/FlightStrips/commit/f27ec909cbee2bcbcc70fc9e135b08b43f01399a))

## [1.4.0](https://github.com/flightstrips/FlightStrips/compare/frontend/v1.3.0...frontend/v1.4.0) (2026-09-13)


### Features

* **aman:** add ACC sequence emphasis ([#684](https://github.com/flightstrips/FlightStrips/issues/684)) ([fc4de8c](https://github.com/flightstrips/FlightStrips/commit/fc4de8cace644fe299fe13c628cc799195d43d6f))
* **aman:** add active runway timelines ([#678](https://github.com/flightstrips/FlightStrips/issues/678)) ([b396c1b](https://github.com/flightstrips/FlightStrips/commit/b396c1bfa92e8dac95b735e70b2f01075f5aea1e))
* **aman:** add authoritative flight recompute command ([#656](https://github.com/flightstrips/FlightStrips/issues/656)) ([dd0635a](https://github.com/flightstrips/FlightStrips/commit/dd0635a6052b918f37a00556bdd0aecd2168248b))
* **aman:** add authorized runway settings controls ([#699](https://github.com/flightstrips/FlightStrips/issues/699)) ([d50e2f6](https://github.com/flightstrips/FlightStrips/commit/d50e2f67e00db251f32d60ceb3352cbc9edfd747))
* **aman:** add compact aircraft target primitive ([#645](https://github.com/flightstrips/FlightStrips/issues/645)) ([c11222a](https://github.com/flightstrips/FlightStrips/commit/c11222a426b1774069e8e7c21654b06d686f0986))
* **aman:** add confirmed audited flight removal ([#704](https://github.com/flightstrips/FlightStrips/issues/704)) ([b2c3bdd](https://github.com/flightstrips/FlightStrips/commit/b2c3bdd3c33779bd5b771caa78f011a968c4b9b8))
* **aman:** add confirmed missed approach action ([#701](https://github.com/flightstrips/FlightStrips/issues/701)) ([61b7509](https://github.com/flightstrips/FlightStrips/commit/61b7509da02780bcf1fec6e096d9e833080abb5a))
* **aman:** add DSEQ transport and controls ([#687](https://github.com/flightstrips/FlightStrips/issues/687)) ([8d1c2ac](https://github.com/flightstrips/FlightStrips/commit/8d1c2ac394379115161e0547f1b1968030fb1479))
* **aman:** add feeder-fix ETA state ([#633](https://github.com/flightstrips/FlightStrips/issues/633)) ([383cec0](https://github.com/flightstrips/FlightStrips/commit/383cec05939b4002daf6c9117248ace36e666fe5))
* **aman:** add GAP command transport ([#693](https://github.com/flightstrips/FlightStrips/issues/693)) ([22fe1a8](https://github.com/flightstrips/FlightStrips/commit/22fe1a834921a02c2ce1a53f74b932599f0aead1))
* **aman:** add GAP controls and timeline rendering ([#697](https://github.com/flightstrips/FlightStrips/issues/697)) ([bab70cf](https://github.com/flightstrips/FlightStrips/commit/bab70cfba133b39ad7b52ec027a443002c248cb8))
* **aman:** add local target field preferences ([#650](https://github.com/flightstrips/FlightStrips/issues/650)) ([7cafc6e](https://github.com/flightstrips/FlightStrips/commit/7cafc6ee054d64ca284999f4aedef50bf00d23e0))
* **aman:** add local timeline selection ([#665](https://github.com/flightstrips/FlightStrips/issues/665)) ([cbadfa5](https://github.com/flightstrips/FlightStrips/commit/cbadfa5325286f7bda9b02ad9429eb27259d8adb))
* **aman:** add manual feeder ETA commands ([#651](https://github.com/flightstrips/FlightStrips/issues/651)) ([505f422](https://github.com/flightstrips/FlightStrips/commit/505f4226840742605469649ba80b88f1e988d164))
* **aman:** add offline VATSIM replay controls ([#714](https://github.com/flightstrips/FlightStrips/issues/714)) ([9971d54](https://github.com/flightstrips/FlightStrips/commit/9971d5454110ea645ebd7b2c1f4922ac2eea34bf))
* **aman:** add paired FMP timelines ([#675](https://github.com/flightstrips/FlightStrips/issues/675)) ([36f69f0](https://github.com/flightstrips/FlightStrips/commit/36f69f06b6832719103e549af58fae32332c2712))
* **aman:** add protected flight runway changes ([#661](https://github.com/flightstrips/FlightStrips/issues/661)) ([51e3513](https://github.com/flightstrips/FlightStrips/commit/51e35136048c4498e8291410dde7a29be6884286))
* **aman:** add shared UTC timeline axis ([#668](https://github.com/flightstrips/FlightStrips/issues/668)) ([8248607](https://github.com/flightstrips/FlightStrips/commit/8248607549acb1de48360b125b063433b29b5dda))
* **aman:** align responsive settings header ([#696](https://github.com/flightstrips/FlightStrips/issues/696)) ([dd132d0](https://github.com/flightstrips/FlightStrips/commit/dd132d0718e14f804cdfa39cd73444e1f8f8bf3d))
* **aman:** expose explicit terminal identities ([#631](https://github.com/flightstrips/FlightStrips/issues/631)) ([86b7ae9](https://github.com/flightstrips/FlightStrips/commit/86b7ae9ae26fde23165519825e064a6946192d89))
* **aman:** expose holding information read model ([#625](https://github.com/flightstrips/FlightStrips/issues/625)) ([b1dd381](https://github.com/flightstrips/FlightStrips/commit/b1dd381939e673d429cccf26d158c38bb4e919bb))
* **aman:** integrate aircraft flight details ([#653](https://github.com/flightstrips/FlightStrips/issues/653)) ([7099723](https://github.com/flightstrips/FlightStrips/commit/7099723ff610cfa849d616e2480a18da501a5a43))
* **aman:** introduce MAESTRO TMT workspace shell ([#659](https://github.com/flightstrips/FlightStrips/issues/659)) ([edf2feb](https://github.com/flightstrips/FlightStrips/commit/edf2febc5d22eab411809b22b12750ae98790591))
* **aman:** make holding graph accessible ([#630](https://github.com/flightstrips/FlightStrips/issues/630)) ([8ee49fb](https://github.com/flightstrips/FlightStrips/commit/8ee49fbe98b1b0fbdcbb94a76b30c23f45623cfd))
* **aman:** navigate warnings to affected flights ([#683](https://github.com/flightstrips/FlightStrips/issues/683)) ([20af880](https://github.com/flightstrips/FlightStrips/commit/20af880232e598b649f25a8d975326d547229080))
* **aman:** position holding graph entries ([#627](https://github.com/flightstrips/FlightStrips/issues/627)) ([3bb043d](https://github.com/flightstrips/FlightStrips/commit/3bb043d2cb702941ee7ade4aa41235c7d1d476e6))
* **aman:** project active runway set to V1 ([#649](https://github.com/flightstrips/FlightStrips/issues/649)) ([9c1be50](https://github.com/flightstrips/FlightStrips/commit/9c1be50cad066b7983da4672923854dfb272a6df))
* **aman:** project authoritative header state ([#690](https://github.com/flightstrips/FlightStrips/issues/690)) ([496786a](https://github.com/flightstrips/FlightStrips/commit/496786a51d1b79dc92b573920e4c3ba64d736f94))
* **aman:** publish current warnings in V1 state ([#673](https://github.com/flightstrips/FlightStrips/issues/673)) ([6190fd3](https://github.com/flightstrips/FlightStrips/commit/6190fd3d0c3fde6d27bbc8c4fafe9d88b132aacc))
* **aman:** render holding information graph ([#629](https://github.com/flightstrips/FlightStrips/issues/629)) ([b762804](https://github.com/flightstrips/FlightStrips/commit/b76280400e7c37c11e041824e995d898566f3655))
* **aman:** show current warnings ([#679](https://github.com/flightstrips/FlightStrips/issues/679)) ([13bafa1](https://github.com/flightstrips/FlightStrips/commit/13bafa16915a0783c623a5a3a357e478f4135900))
* **capacity:** add Extra Flight controls and overlays ([#711](https://github.com/flightstrips/FlightStrips/issues/711)) ([b4db593](https://github.com/flightstrips/FlightStrips/commit/b4db5939f780cd321cf52a2e7b4b5905b09bcf12))
* **closure:** add runway closure controls and overlays ([#706](https://github.com/flightstrips/FlightStrips/issues/706)) ([5227b6d](https://github.com/flightstrips/FlightStrips/commit/5227b6dd64c5b58ac6525d2d11ddb5bd59fa87ab))
* **coordination:** add controller decision inbox ([#702](https://github.com/flightstrips/FlightStrips/issues/702)) ([89f5604](https://github.com/flightstrips/FlightStrips/commit/89f56048ea9dc480214f950ecd61fcfa682490a9))
* **coordination:** add FMP request dialog ([#698](https://github.com/flightstrips/FlightStrips/issues/698)) ([c8ee934](https://github.com/flightstrips/FlightStrips/commit/c8ee934d3d4f333b0756d386d8f91d033171d9df))
* **coordination:** correlate accepted requests with clearances ([#709](https://github.com/flightstrips/FlightStrips/issues/709)) ([f228c04](https://github.com/flightstrips/FlightStrips/commit/f228c047e0697fedbff8a3171349bb751f4ee5bd))
* **tma:** publish AMAN freeze protection ([#669](https://github.com/flightstrips/FlightStrips/issues/669)) ([b4acf3c](https://github.com/flightstrips/FlightStrips/commit/b4acf3cd2ee4a94c300d762cc64a8e26ffabe1e8))


### Bug Fixes

* **aman:** align workspace with current Figma design ([#723](https://github.com/flightstrips/FlightStrips/issues/723)) ([feb4bd8](https://github.com/flightstrips/FlightStrips/commit/feb4bd832eaf46efadd0c53f1f85301aea078c24))
* **aman:** align workspace with Figma design ([#721](https://github.com/flightstrips/FlightStrips/issues/721)) ([015ff72](https://github.com/flightstrips/FlightStrips/commit/015ff724a5a9c893307ef429dcc1e4093b0ffb2b))
* **aman:** derive FMP authority from position ([#727](https://github.com/flightstrips/FlightStrips/issues/727)) ([7620a63](https://github.com/flightstrips/FlightStrips/commit/7620a63abcb89f67b96b8bb92291e0206b606a98))

## [1.3.0](https://github.com/flightstrips/FlightStrips/compare/frontend/v1.2.2...frontend/v1.3.0) (2026-09-11)


### Features

* **aman:** add live go-around confirmation ([#602](https://github.com/flightstrips/FlightStrips/issues/602)) ([5193fb6](https://github.com/flightstrips/FlightStrips/commit/5193fb6314007fcb9f9906f8061d2e76705d7dc9))
* **aman:** add TMT traffic prediction ([#601](https://github.com/flightstrips/FlightStrips/issues/601)) ([f4b78a3](https://github.com/flightstrips/FlightStrips/commit/f4b78a3d2761c5d45fbd4774909c9bee38b52942))
* **aman:** display rounded gain lose guidance ([#595](https://github.com/flightstrips/FlightStrips/issues/595)) ([d03a8e6](https://github.com/flightstrips/FlightStrips/commit/d03a8e6cbea42fde4ee2be15bc599a4164876970))


### Bug Fixes

* align WTC/L sequencing with RETA policy ([#599](https://github.com/flightstrips/FlightStrips/issues/599)) ([844e1d6](https://github.com/flightstrips/FlightStrips/commit/844e1d62e295b25dd52dd69bd57f69a463d7d998))
* **aman:** enable server-authorized FMP controls ([#596](https://github.com/flightstrips/FlightStrips/issues/596)) ([dea967a](https://github.com/flightstrips/FlightStrips/commit/dea967a76058f504a92dbf30c75ea6bc3b4bf0a5))
* **aman:** separate runway selection from arrival rates ([#597](https://github.com/flightstrips/FlightStrips/issues/597)) ([d0d2a6b](https://github.com/flightstrips/FlightStrips/commit/d0d2a6b3a6465727ad1835c9593df393ac7af698))

## [1.2.2](https://github.com/flightstrips/FlightStrips/compare/frontend/v1.2.1...frontend/v1.2.2) (2026-09-08)


### Bug Fixes

* **stand:** clear stale EST occupancy blocks ([#550](https://github.com/flightstrips/FlightStrips/issues/550)) ([c0588f9](https://github.com/flightstrips/FlightStrips/commit/c0588f9ea8da92596f1752a3d7b68d727af116b3))

## [1.2.1](https://github.com/flightstrips/FlightStrips/compare/frontend/v1.2.0...frontend/v1.2.1) (2026-09-07)


### Bug Fixes

* **strip:** align EST transfer styling ([#542](https://github.com/flightstrips/FlightStrips/issues/542)) ([a34a027](https://github.com/flightstrips/FlightStrips/commit/a34a0277dbeb10df27f61981e23698b3a159fbab))

## [1.2.0](https://github.com/flightstrips/FlightStrips/compare/frontend/v1.1.2...frontend/v1.2.0) (2026-09-07)


### Features

* redesign the public landing page ([10efb7e](https://github.com/flightstrips/FlightStrips/commit/10efb7e273e5ab1ad96d924c365f07ca132061ba))


### Bug Fixes

* **strip:** route mismatched runways and allow force assume ([#540](https://github.com/flightstrips/FlightStrips/issues/540)) ([ff3dd93](https://github.com/flightstrips/FlightStrips/commit/ff3dd933b4b29f4646ca13ee05b80153df728ea6))

## [1.1.2](https://github.com/flightstrips/FlightStrips/compare/frontend/v1.1.1...frontend/v1.1.2) (2026-09-05)


### Bug Fixes

* **session:** automatically select EST for SEQ PLN ([#518](https://github.com/flightstrips/FlightStrips/issues/518)) ([84712c0](https://github.com/flightstrips/FlightStrips/commit/84712c000c1c82f1513583b60959c0149343f08c))

## [1.1.1](https://github.com/flightstrips/FlightStrips/compare/frontend/v1.1.0...frontend/v1.1.1) (2026-09-05)


### Bug Fixes

* **strip:** show aircraft details on taxi departures ([#513](https://github.com/flightstrips/FlightStrips/issues/513)) ([5ed35eb](https://github.com/flightstrips/FlightStrips/commit/5ed35ebe925b87cd5b83359ec5aa368ec6568529))
* **strip:** show orange EST push state ([#514](https://github.com/flightstrips/FlightStrips/issues/514)) ([b769371](https://github.com/flightstrips/FlightStrips/commit/b769371be43943e3861e21a3c2a04057e58cc75f))
* **strip:** show registration on apron arrival strips ([#509](https://github.com/flightstrips/FlightStrips/issues/509)) ([6649885](https://github.com/flightstrips/FlightStrips/commit/66498853a919fffda87b4ea3475d066c5c4faa4f))

## [1.1.0](https://github.com/flightstrips/FlightStrips/compare/frontend/v1.0.1...frontend/v1.1.0) (2026-09-04)


### Features

* **frontend:** temp go around sound ([145d82a](https://github.com/flightstrips/FlightStrips/commit/145d82a739a686dedd9fb0d5c1640cd493c89479))


### Bug Fixes

* **clearance:** ignore own cross-coupled and observer positions ([#505](https://github.com/flightstrips/FlightStrips/issues/505)) ([bfd501b](https://github.com/flightstrips/FlightStrips/commit/bfd501b16b5f6a9cb33635f4ac6be46ad459f944))

## [1.0.1](https://github.com/flightstrips/FlightStrips/compare/frontend/v1.0.0...frontend/v1.0.1) (2026-09-04)


### Bug Fixes

* **strip:** keep completed departures hidden ([#498](https://github.com/flightstrips/FlightStrips/issues/498)) ([9c03802](https://github.com/flightstrips/FlightStrips/commit/9c0380235ae05003db6e73001225a29ff3fa93fa))

## [1.0.0](https://github.com/flightstrips/FlightStrips/compare/frontend/v0.54.0...frontend/v1.0.0) (2026-09-03)


### ⚠ BREAKING CHANGES

* **cdm:** unify TOBT and sequencing authority ([#492](https://github.com/flightstrips/FlightStrips/issues/492))

### Features

* **strip:** allow movement across workflow bays ([#487](https://github.com/flightstrips/FlightStrips/issues/487)) ([70aa133](https://github.com/flightstrips/FlightStrips/commit/70aa133837205c271378828c16084afb66b38c01))


### Bug Fixes

* **cdm:** unify TOBT and sequencing authority ([#492](https://github.com/flightstrips/FlightStrips/issues/492)) ([a001118](https://github.com/flightstrips/FlightStrips/commit/a0011189ddd6ccc88c2a50214a9d6ea3eac046e5))
* harden synchronization, validation, and strip state ([#496](https://github.com/flightstrips/FlightStrips/issues/496)) ([2cb1d00](https://github.com/flightstrips/FlightStrips/commit/2cb1d00dc7cbd8f6e52d56de4fcdef5f0ae0b637))
* **stand:** correct EST stand status actions ([#485](https://github.com/flightstrips/FlightStrips/issues/485)) ([710dd0e](https://github.com/flightstrips/FlightStrips/commit/710dd0e8275919633174a62bdca5b2796a115906))
* **stand:** hide SAT assignments from EST ([#480](https://github.com/flightstrips/FlightStrips/issues/480)) ([2201e21](https://github.com/flightstrips/FlightStrips/commit/2201e21cac8c25596c3fd1c20442283030f76c69))
* **stand:** improve monitoring timeline and recovery ([#479](https://github.com/flightstrips/FlightStrips/issues/479)) ([11d4e52](https://github.com/flightstrips/FlightStrips/commit/11d4e52fc1f5a1c12d3d1eedddc756d4e494dccb))
* **stand:** stabilize lifecycle assignments ([#486](https://github.com/flightstrips/FlightStrips/issues/486)) ([56ec137](https://github.com/flightstrips/FlightStrips/commit/56ec137c933436cfe28685a94f9b7a9e5f8fe88d))
* **strip:** align bay design and touch interactions ([#497](https://github.com/flightstrips/FlightStrips/issues/497)) ([2dc0dd1](https://github.com/flightstrips/FlightStrips/commit/2dc0dd1db25726ce19b675bd0aa09d97f37c1504))
* **strip:** parse VATSIM transceiver coverage ([#488](https://github.com/flightstrips/FlightStrips/issues/488)) ([bf8436c](https://github.com/flightstrips/FlightStrips/commit/bf8436c74a70182abd1c507173dd9698c450a60e))
* **strip:** prioritize validation issues ([#495](https://github.com/flightstrips/FlightStrips/issues/495)) ([77e3441](https://github.com/flightstrips/FlightStrips/commit/77e34413eba684f46e4689cd81dbcc1ad32c7f6c))
* **strip:** restore validation interactions ([#491](https://github.com/flightstrips/FlightStrips/issues/491)) ([bad8437](https://github.com/flightstrips/FlightStrips/commit/bad8437d62c0358431249b5c1ea732ecac0344bb))
* **strip:** restrict non-cleared bay transfers ([#490](https://github.com/flightstrips/FlightStrips/issues/490)) ([ebe490d](https://github.com/flightstrips/FlightStrips/commit/ebe490d59acc974fed5cd76c370fcfaaf1b25de8))
* **strip:** simplify apron taxi departure actions ([#483](https://github.com/flightstrips/FlightStrips/issues/483)) ([1765f41](https://github.com/flightstrips/FlightStrips/commit/1765f4120a7542193baefde175f220c5eca63ea4))

## [0.54.0](https://github.com/flightstrips/FlightStrips/compare/frontend/v0.53.2...frontend/v0.54.0) (2026-08-16)


### Features

* **docs:** Cleanup & rewrite of many articles ([bc5cf71](https://github.com/flightstrips/FlightStrips/commit/bc5cf71e82f8260d403ab9f7e2a42636311b8939))

## [0.53.2](https://github.com/flightstrips/FlightStrips/compare/frontend/v0.53.1...frontend/v0.53.2) (2026-08-11)


### Bug Fixes

* **stand:** prevent unsafe allocation overlaps ([#461](https://github.com/flightstrips/FlightStrips/issues/461)) ([7e9d514](https://github.com/flightstrips/FlightStrips/commit/7e9d514780a2a6abb7fc15d7a1b70fcd51c8bb76))

## [0.53.1](https://github.com/flightstrips/FlightStrips/compare/frontend/v0.53.0...frontend/v0.53.1) (2026-08-10)


### Bug Fixes

* **stand:** correct allocation lifecycle and timeline ([#460](https://github.com/flightstrips/FlightStrips/issues/460)) ([f025b07](https://github.com/flightstrips/FlightStrips/commit/f025b07ac35f797ffddc8452c70f8095120ed924))

## [0.53.0](https://github.com/flightstrips/FlightStrips/compare/frontend/v0.52.0...frontend/v0.53.0) (2026-08-09)


### Features

* **aman:** improve arrival prediction and replay diagnostics ([#450](https://github.com/flightstrips/FlightStrips/issues/450)) ([7c11856](https://github.com/flightstrips/FlightStrips/commit/7c118568b9eaad9318978b65053b8f38c52a71e3))

## [0.52.0](https://github.com/flightstrips/FlightStrips/compare/frontend/v0.51.0...frontend/v0.52.0) (2026-07-27)


### Features

* **cdm:** display active departure rates ([#445](https://github.com/flightstrips/FlightStrips/issues/445)) ([5c873e4](https://github.com/flightstrips/FlightStrips/commit/5c873e4ffc873650f55109db21b926f39c964f3a))

## [0.51.0](https://github.com/flightstrips/FlightStrips/compare/frontend/v0.50.0...frontend/v0.51.0) (2026-07-25)


### Features

* **stand:** show live EFB stand availability ([#438](https://github.com/flightstrips/FlightStrips/issues/438)) ([f5f494a](https://github.com/flightstrips/FlightStrips/commit/f5f494adf2e9f6f10d7544039ff95d8c2f32d116))

## [0.50.0](https://github.com/flightstrips/FlightStrips/compare/frontend/v0.49.0...frontend/v0.50.0) (2026-07-25)


### Features

* **efb:** add arrival briefing ([#433](https://github.com/flightstrips/FlightStrips/issues/433)) ([b57c7db](https://github.com/flightstrips/FlightStrips/commit/b57c7db07f4526bc57a6e5b3c97059710fb60dd4))
* **efb:** improve ChartFox chart selection ([#435](https://github.com/flightstrips/FlightStrips/issues/435)) ([9afba3e](https://github.com/flightstrips/FlightStrips/commit/9afba3e63a74f4c4a69d4337c79c5b750703e053))
* **sat:** improve stand assignment status ([#437](https://github.com/flightstrips/FlightStrips/issues/437)) ([eb62850](https://github.com/flightstrips/FlightStrips/commit/eb628503f56efdd0600aa88af6e8ab4b1870fc39))

## [0.49.0](https://github.com/flightstrips/FlightStrips/compare/frontend/v0.48.0...frontend/v0.49.0) (2026-07-24)


### Features

* **aman:** add FMP controls ([#418](https://github.com/flightstrips/FlightStrips/issues/418)) ([731d789](https://github.com/flightstrips/FlightStrips/commit/731d7894e40aad82ed859d52f0ee17cf237a1e0b))
* **aman:** add timeline presentation ([#419](https://github.com/flightstrips/FlightStrips/issues/419)) ([3e2b9b2](https://github.com/flightstrips/FlightStrips/commit/3e2b9b2a294d6f6a205ac11fb821fab09bfa7e14))
* **aman:** align timeline with AMAN design ([#422](https://github.com/flightstrips/FlightStrips/issues/422)) ([72fb01d](https://github.com/flightstrips/FlightStrips/commit/72fb01d3e7cb774c2e4c28b0768f2ca1f3382459))
* **aman:** define frontend state contract ([#416](https://github.com/flightstrips/FlightStrips/issues/416)) ([a3347ee](https://github.com/flightstrips/FlightStrips/commit/a3347eec0b1fcef6f6f3820a8171d5a5535862ff))
* **aman:** implement CPH calculation and STAR spacing ([#421](https://github.com/flightstrips/FlightStrips/issues/421)) ([81e7c5c](https://github.com/flightstrips/FlightStrips/commit/81e7c5c414a1f8d74d1f1b15e373ce96ad0e1a1b))
* **efb:** add ChartFox procedure charts ([#425](https://github.com/flightstrips/FlightStrips/issues/425)) ([56e5b78](https://github.com/flightstrips/FlightStrips/commit/56e5b78243f23bb72d7e2e49a0dc8cb6394dcf65))
* **efb:** show published arrival data ([#426](https://github.com/flightstrips/FlightStrips/issues/426)) ([b4e0575](https://github.com/flightstrips/FlightStrips/commit/b4e05755eea3cc8c5709861ba207e5adb3309d94))


### Bug Fixes

* **aman:** Improvements to AMAN and details page ([#424](https://github.com/flightstrips/FlightStrips/issues/424)) ([df97932](https://github.com/flightstrips/FlightStrips/commit/df97932514b2baebfad7c02ddc43b401dccb3c5d))
* **traffic-board:** link EFB tile to flight board ([#407](https://github.com/flightstrips/FlightStrips/issues/407)) ([322f65e](https://github.com/flightstrips/FlightStrips/commit/322f65e61a7b841096fffbfa045b7bbd75e5e1f0))

## [0.48.0](https://github.com/flightstrips/FlightStrips/compare/frontend/v0.47.0...frontend/v0.48.0) (2026-07-22)


### Features

* **efb:** add contextual departure briefing and handover ([#403](https://github.com/flightstrips/FlightStrips/issues/403)) ([8adb8ab](https://github.com/flightstrips/FlightStrips/commit/8adb8ab3a202ae194c0a9b409110b12fe7f19af6))
* **strip:** add tactical strip ownership ([#395](https://github.com/flightstrips/FlightStrips/issues/395)) ([dbe1784](https://github.com/flightstrips/FlightStrips/commit/dbe178412e7eb3f9b9b3d12aa9c8ec4c0689289c))


### Bug Fixes

* **cdm:** restore START REQ stand styling ([#396](https://github.com/flightstrips/FlightStrips/issues/396)) ([e21a446](https://github.com/flightstrips/FlightStrips/commit/e21a44611bf9bd176ce59d9e5cacfb61de58d606))
* **landing:** repair public page links ([#404](https://github.com/flightstrips/FlightStrips/issues/404)) ([5e98393](https://github.com/flightstrips/FlightStrips/commit/5e98393a3f4f87bb4d5785134f25d18471853053))
* **strip:** color H and L WTC labels ([#397](https://github.com/flightstrips/FlightStrips/issues/397)) ([ae3aa1f](https://github.com/flightstrips/FlightStrips/commit/ae3aa1fc78bc954707784dc23ce655f7947712c0))
* **strip:** improve EST transfer robustness ([#402](https://github.com/flightstrips/FlightStrips/issues/402)) ([368f431](https://github.com/flightstrips/FlightStrips/commit/368f43118c61b5c9e8005a703168c83dfaa7bb6f))

## [0.47.0](https://github.com/flightstrips/FlightStrips/compare/frontend/v0.46.1...frontend/v0.47.0) (2026-07-20)


### Features

* **handover:** resolve EKCH transfers from radio coverage ([#386](https://github.com/flightstrips/FlightStrips/issues/386)) ([6dccd12](https://github.com/flightstrips/FlightStrips/commit/6dccd12d857e9d0b86da4ff9947c62e09fea8933))


### Bug Fixes

* **cdm:** update tower departure CTOT display ([#387](https://github.com/flightstrips/FlightStrips/issues/387)) ([f13ae1f](https://github.com/flightstrips/FlightStrips/commit/f13ae1fa2a73d63c8d7314d3f64f5f2038fb87b0))
* **strip:** update concerned SI and departure border colors ([#384](https://github.com/flightstrips/FlightStrips/issues/384)) ([279761e](https://github.com/flightstrips/FlightStrips/commit/279761ee6761a9d2025f294d7d2b25975f8c2cf9))

## [0.46.1](https://github.com/flightstrips/FlightStrips/compare/frontend/v0.46.0...frontend/v0.46.1) (2026-07-18)


### Bug Fixes

* **stand:** preserve assignments during stand conflicts ([14d4f42](https://github.com/flightstrips/FlightStrips/commit/14d4f425d831b4cbf041e5827e0176664fc5fc18))

## [0.46.0](https://github.com/flightstrips/FlightStrips/compare/frontend/v0.45.0...frontend/v0.46.0) (2026-07-18)


### Features

* add authenticated EFB behind feature flag ([#348](https://github.com/flightstrips/FlightStrips/issues/348)) ([b9fb84e](https://github.com/flightstrips/FlightStrips/commit/b9fb84ea9522a26cc9090468713568bef5be5c30))
* refresh EFB interface and briefing assets ([#357](https://github.com/flightstrips/FlightStrips/issues/357)) ([f6233bd](https://github.com/flightstrips/FlightStrips/commit/f6233bd16a672b274fea4f772e771ebe7e742437))
* **sat:** add local test console ([#361](https://github.com/flightstrips/FlightStrips/issues/361)) ([782afae](https://github.com/flightstrips/FlightStrips/commit/782afae462081ddce1c2a32d5da07ee6e8c66c1e))
* **stand:** add system status diagnostics ([#358](https://github.com/flightstrips/FlightStrips/issues/358)) ([8f926b3](https://github.com/flightstrips/FlightStrips/commit/8f926b35f762968a5906d8dd9abaa46943698f28))
* **strip:** show arrival STAR in EFB ([#353](https://github.com/flightstrips/FlightStrips/issues/353)) ([d2431cb](https://github.com/flightstrips/FlightStrips/commit/d2431cb37783691d35fc9d632586bf2f82361583))
* **strip:** store arrival STAR ([#347](https://github.com/flightstrips/FlightStrips/issues/347)) ([02747f2](https://github.com/flightstrips/FlightStrips/commit/02747f28c25f9fd5e83655392164fdcbc49c5388))


### Bug Fixes

* **cdm:** align EST startup states ([#354](https://github.com/flightstrips/FlightStrips/issues/354)) ([3567888](https://github.com/flightstrips/FlightStrips/commit/3567888699c5134c393a8b53ea82395f2b10ab59))
* **cdm:** synchronize startup request timing ([#355](https://github.com/flightstrips/FlightStrips/issues/355)) ([53db077](https://github.com/flightstrips/FlightStrips/commit/53db07714180cd5afae83e21dc77f55e39f36674))
* **stand:** prefer current stand occupants in SEQ ([#352](https://github.com/flightstrips/FlightStrips/issues/352)) ([32f71e4](https://github.com/flightstrips/FlightStrips/commit/32f71e49a369d9ec2d88631be106ae6881439705))
* **stand:** synchronize lifecycle removals and adjacency ([#340](https://github.com/flightstrips/FlightStrips/issues/340)) ([eed49fb](https://github.com/flightstrips/FlightStrips/commit/eed49fb998d0543c3e2a7c7b272043bf3a4d8e26))
* Test console provide correct snapshot time ([#362](https://github.com/flightstrips/FlightStrips/issues/362)) ([6e253b9](https://github.com/flightstrips/FlightStrips/commit/6e253b9d25e522a9ec98dd07a685587732152d44))

## [0.45.0](https://github.com/flightstrips/FlightStrips/compare/frontend/v0.44.0...frontend/v0.45.0) (2026-07-12)


### Features

* **stand:** add strip assignment workflow ([#289](https://github.com/flightstrips/FlightStrips/issues/289)) ([376ee54](https://github.com/flightstrips/FlightStrips/commit/376ee545f30aa92e5c548a579bcbb2717db10cd6))
* **stand:** complete SAT controller integration ([#287](https://github.com/flightstrips/FlightStrips/issues/287)) ([f35bcca](https://github.com/flightstrips/FlightStrips/commit/f35bcca32dc4bcfa4b78193d47bd42b5b7d4e777))
* **stand:** integrate EST board with SAT backend assignment and block metadata ([#286](https://github.com/flightstrips/FlightStrips/issues/286)) ([d37e8a9](https://github.com/flightstrips/FlightStrips/commit/d37e8a9445c8ad09b98aca5c2e411f92e5830147))


### Bug Fixes

* **stand:** keep VATSIM-only departures hidden ([#295](https://github.com/flightstrips/FlightStrips/issues/295)) ([66f4dc7](https://github.com/flightstrips/FlightStrips/commit/66f4dc7f2181f287d30eed621069da1980801d15))

## [0.44.0](https://github.com/flightstrips/FlightStrips/compare/frontend/v0.43.0...frontend/v0.44.0) (2026-07-07)


### Features

* **callsigns:** source spoken callsigns from the Euroscope plugin ([#234](https://github.com/flightstrips/FlightStrips/issues/234)) ([5354294](https://github.com/flightstrips/FlightStrips/commit/5354294c0afa48fb53174120a457bd49783680b5))
* **CDM:** use CDM slot label for CTOT display ([#233](https://github.com/flightstrips/FlightStrips/issues/233)) ([8070a97](https://github.com/flightstrips/FlightStrips/commit/8070a97f08851a6e233dbb0428463e9289e7d968))
* Confirm voice clearance on cleared PDC moves ([#240](https://github.com/flightstrips/FlightStrips/issues/240)) ([6fdd6e8](https://github.com/flightstrips/FlightStrips/commit/6fdd6e8ebdd49c3223c75094e73c75b73f9731ad))
* **frontend:** add ECFMP restriction highlights in FlightPlanDialog ([2d57cc1](https://github.com/flightstrips/FlightStrips/commit/2d57cc1d04e1f21c6f6286def6e774501420c772)), closes [#221](https://github.com/flightstrips/FlightStrips/issues/221)
* **frontend:** add ECFMP restriction highlights to strip components ([ad1f8d8](https://github.com/flightstrips/FlightStrips/commit/ad1f8d8b1a810455205be47273ab2d515050c7fe)), closes [#221](https://github.com/flightstrips/FlightStrips/issues/221)
* **frontend:** add ECFMP restriction models, store updates, and helper functions ([e97cb68](https://github.com/flightstrips/FlightStrips/commit/e97cb680b0ed4f19bfba32f3cc8b3df940f58e28)), closes [#221](https://github.com/flightstrips/FlightStrips/issues/221)
* **frontend:** add MandatoryRouteDialog for ECFMP mandatory routes ([27ae0a0](https://github.com/flightstrips/FlightStrips/commit/27ae0a0b0fc889937aa7f6d2f2e1d56a5594ecd6)), closes [#221](https://github.com/flightstrips/FlightStrips/issues/221)
* **pdc:** implement mandatory route clearance flow behind feature flag ([a829e39](https://github.com/flightstrips/FlightStrips/commit/a829e39cc356eaa12d5bba09fd6634389667cb9b))
* **pilot:** Expand pilot flight details ([cf4c5c8](https://github.com/flightstrips/FlightStrips/commit/cf4c5c8e2b56ea7c5fa2b31dce7db8431d6ebd88))
* **strip:** rename IATA TYPE to SPOKEN C/S and add text-shrinking for spoken callsign ([#262](https://github.com/flightstrips/FlightStrips/issues/262)) ([5a3cb97](https://github.com/flightstrips/FlightStrips/commit/5a3cb97bda98cd813fdb77e1cbc8f87c90e794a6))


### Bug Fixes

* **ecfmp:** clear mandatory route restriction after strip is cleared ([#256](https://github.com/flightstrips/FlightStrips/issues/256)) ([0b0ae65](https://github.com/flightstrips/FlightStrips/commit/0b0ae65c2d62673c44d66a643c6ae9301638f339))
* **ecfmp:** resolve critical bugs in ECFMP restriction implementation ([9fd6a3e](https://github.com/flightstrips/FlightStrips/commit/9fd6a3e69c84913ab8d9bbf08fe978d58d6dc3fd)), closes [#221](https://github.com/flightstrips/FlightStrips/issues/221)

## [0.43.0](https://github.com/flightstrips/FlightStrips/compare/frontend/v0.42.0...frontend/v0.43.0) (2026-05-25)


### Features

* **frontend,backend:** highlight manual TOBT times ([04cabb1](https://github.com/flightstrips/FlightStrips/commit/04cabb1cd0b3de4d3a8002261e22b71684b17ff9)), closes [#201](https://github.com/flightstrips/FlightStrips/issues/201)


### Bug Fixes

* **cdm:** batch websocket updates and cap backend memory ([76239a5](https://github.com/flightstrips/FlightStrips/commit/76239a536c8044f039bc2b1e9d388751a4bd3deb))

## [0.42.0](https://github.com/flightstrips/FlightStrips/compare/frontend/v0.41.0...frontend/v0.42.0) (2026-05-17)


### Features

* **controlzone:** add CONTROLZONE strip workflow ([49ac51c](https://github.com/flightstrips/FlightStrips/commit/49ac51cb24a0b8e2ab0c78dc68a6f38478067780))


### Bug Fixes

* missing colors ([8931c30](https://github.com/flightstrips/FlightStrips/commit/8931c30e6f025f256c94167da06af8e6a6ae7011))

## [0.41.0](https://github.com/flightstrips/FlightStrips/compare/frontend/v0.40.0...frontend/v0.41.0) (2026-05-16)


### Features

* **backend,frontend,plugin:** track client versions ([7c6d509](https://github.com/flightstrips/FlightStrips/commit/7c6d509aac88cb49980bd3fb54fa61ec5e559c5a))

## [0.40.0](https://github.com/flightstrips/FlightStrips/compare/frontend/v0.39.0...frontend/v0.40.0) (2026-05-15)


### Features

* **vacs:** use controller LAN IP for associated frontends ([d1a32b0](https://github.com/flightstrips/FlightStrips/commit/d1a32b0223f4e589774b63982e502e418034d03a))

## [0.39.0](https://github.com/flightstrips/FlightStrips/compare/frontend/v0.38.4...frontend/v0.39.0) (2026-05-15)


### Features

* **frontend,docs:** optional VACS remote host in settings ([9a1802d](https://github.com/flightstrips/FlightStrips/commit/9a1802dfea2ad1ec9ca623599619f112d62e20a8))
* **frontend,docs:** outgoing VACS ringing UI and user documentation ([8d786c4](https://github.com/flightstrips/FlightStrips/commit/8d786c43c962c4a4d42827f36a738993edb3718a))

## [0.38.4](https://github.com/flightstrips/FlightStrips/compare/frontend/v0.38.3...frontend/v0.38.4) (2026-05-15)


### Bug Fixes

* **frontend:** buiild error resolved ([d0bf3ad](https://github.com/flightstrips/FlightStrips/commit/d0bf3adbf6b0cf3f6413b4edb3b27bfbffbd7c42))

## [0.38.3](https://github.com/flightstrips/FlightStrips/compare/frontend/v0.38.2...frontend/v0.38.3) (2026-05-15)


### Bug Fixes

* **frontend:** send CallSource struct for VACS signaling_start_call ([54a9416](https://github.com/flightstrips/FlightStrips/commit/54a94160cc58af33fb2f48dbb082071bfa95132a))

## [0.38.2](https://github.com/flightstrips/FlightStrips/compare/frontend/v0.38.1...frontend/v0.38.2) (2026-05-15)


### Bug Fixes

* **frontend:** use lowercase VACS call target enum tags ([2266e36](https://github.com/flightstrips/FlightStrips/commit/2266e369ed7f5e8bb1a494654129fd6417fce128))

## [0.38.1](https://github.com/flightstrips/FlightStrips/compare/frontend/v0.38.0...frontend/v0.38.1) (2026-05-15)


### Bug Fixes

* **frontend:** fix VACS dial errors and simplify end-call button ([a00510d](https://github.com/flightstrips/FlightStrips/commit/a00510d8e1f44177e64a929548107bbfb88bd227))

## [0.38.0](https://github.com/flightstrips/FlightStrips/compare/frontend/v0.37.0...frontend/v0.38.0) (2026-05-15)


### Features

* **frontend:** add VACS voice integration to command bar ([fe6ef3d](https://github.com/flightstrips/FlightStrips/commit/fe6ef3dee4b6981118fb0458d0f80a144c913366))

## [0.37.0](https://github.com/flightstrips/FlightStrips/compare/frontend/v0.36.2...frontend/v0.37.0) (2026-05-13)


### Features

* **branding:** added new logo as favicon ([761de56](https://github.com/flightstrips/FlightStrips/commit/761de5634d14691cfc31e004eb5ab891bd933464))
* **frontend:** Added logo to loading pages ([fcac0b6](https://github.com/flightstrips/FlightStrips/commit/fcac0b67d2406a3ae29c0db093512f87be0cce85))


### Bug Fixes

* **public:** broken login button ([1eccdc8](https://github.com/flightstrips/FlightStrips/commit/1eccdc8d03f1d6025f7a0d2a176e41c174dfe630))

## [0.36.2](https://github.com/flightstrips/FlightStrips/compare/frontend/v0.36.1...frontend/v0.36.2) (2026-05-12)


### Bug Fixes

* keep arrivals out of departure bays ([4b26c7b](https://github.com/flightstrips/FlightStrips/commit/4b26c7b59a40f54859409c8a074e0c4f9576a70a))

## [0.36.1](https://github.com/flightstrips/FlightStrips/compare/frontend/v0.36.0...frontend/v0.36.1) (2026-05-12)


### Bug Fixes

* half strips ([31890d7](https://github.com/flightstrips/FlightStrips/commit/31890d7af4b58fba2c90407c0e41ddc29f35a89a))

## [0.36.0](https://github.com/flightstrips/FlightStrips/compare/frontend/v0.35.2...frontend/v0.36.0) (2026-05-11)


### Features

* **Public Site:** Refactor design ([a853dad](https://github.com/flightstrips/FlightStrips/commit/a853dad45465dfbca14b363da0415f8e0945439b))

## [0.35.2](https://github.com/flightstrips/FlightStrips/compare/frontend/v0.35.1...frontend/v0.35.2) (2026-05-10)


### Bug Fixes

* allow force assume during transfers ([82943e3](https://github.com/flightstrips/FlightStrips/commit/82943e3536da6b30052b29bb70a9ce57252921b0))

## [0.35.1](https://github.com/flightstrips/FlightStrips/compare/frontend/v0.35.0...frontend/v0.35.1) (2026-05-10)


### Bug Fixes

* allow startup cdm ready from TSAT and CTOT ([0958f9b](https://github.com/flightstrips/FlightStrips/commit/0958f9bcd4371a6757206bcc2dc78ccdf664edc6))
* show next freq under strip callsign ([a6ccc51](https://github.com/flightstrips/FlightStrips/commit/a6ccc5177e3086a3f1cb2a64b5164c7074717b59))

## [0.35.0](https://github.com/flightstrips/FlightStrips/compare/frontend/v0.34.2...frontend/v0.35.0) (2026-05-10)


### Features

* **ACDM:** expand departure CDM engine ([80fe451](https://github.com/flightstrips/FlightStrips/commit/80fe451dfdcc7dfdc3556f03350bed117b91bd3a))
* **ACDM:** flag invalid phase TOBT ([3e89c41](https://github.com/flightstrips/FlightStrips/commit/3e89c411643f14f4b124ece483370a8d380947cf))
* **ACDM:** prioritize CTOT and sync LVP ([dec7f8e](https://github.com/flightstrips/FlightStrips/commit/dec7f8e9df829210033db044ad0b3334d66c7dd4))
* **cdm:** add standalone sequence page ([4ee51da](https://github.com/flightstrips/FlightStrips/commit/4ee51da5fa1b9a46074c9b0f3e3a74f0d97a54f1))
* **SEQ:** startup ready ([72b66d6](https://github.com/flightstrips/FlightStrips/commit/72b66d62d5e3371d6720b793773c0cc0a59e9d27)), closes [#202](https://github.com/flightstrips/FlightStrips/issues/202)
* support sector-aware next display ([a7915f7](https://github.com/flightstrips/FlightStrips/commit/a7915f7b7c5b14464ac260a5e33b5a449a297c2c))


### Bug Fixes

* **ACDM:** enforce cdm_ready flow ([232d19f](https://github.com/flightstrips/FlightStrips/commit/232d19f1a705fc8ee2119da43025137c4dfd4576))
* add missing stand ([a00b3fb](https://github.com/flightstrips/FlightStrips/commit/a00b3fb07ecfb13ab6b2c1ab34a95bca03700c45))
* **est:** always show CTOT ready background in seq display ([7121864](https://github.com/flightstrips/FlightStrips/commit/7121864bd9cf86ed09665c3216be71c13635f071))
* **est:** improve CTOT contrast on EST board ([2cb5f6e](https://github.com/flightstrips/FlightStrips/commit/2cb5f6e8ae9aa7b73009662fdb5d222fbb3eea3d))
* **est:** keep inbound callsigns visible on seq display ([e6da32f](https://github.com/flightstrips/FlightStrips/commit/e6da32f3d07224ee27d1b09beb85159160c259be))
* **est:** match unoccupied stand color ([39a0e6b](https://github.com/flightstrips/FlightStrips/commit/39a0e6b89e3eaa22ce549be3eccf78862abcf959)), closes [#198](https://github.com/flightstrips/FlightStrips/issues/198)
* **est:** move MRK highlight off CTOT row ([#199](https://github.com/flightstrips/FlightStrips/issues/199) [#200](https://github.com/flightstrips/FlightStrips/issues/200)) ([4b3ba2a](https://github.com/flightstrips/FlightStrips/commit/4b3ba2a04e707da7b09988cd7c3ec74886c2769b))
* require two clicks to show menu ([95a4f75](https://github.com/flightstrips/FlightStrips/commit/95a4f750fbc85bcbecc16d60f433553ace8af5ed))
* scope CTWR frequency to EKCH controllers ([129c34d](https://github.com/flightstrips/FlightStrips/commit/129c34d5497c3074d071c6833b7661d0026c9c10))

## [0.34.2](https://github.com/flightstrips/FlightStrips/compare/frontend/v0.34.1...frontend/v0.34.2) (2026-05-04)


### Features

* Added G117 thru G119 ([8c342b3](https://github.com/flightstrips/FlightStrips/commit/8c342b317e530adb9668d724d3bf7d0e211f86e1))


### Bug Fixes

* F stands are not CARGO ([25861d5](https://github.com/flightstrips/FlightStrips/commit/25861d5f041490b6e4db1e3b3cf32549de2378df))
* **frontend:** prevent reload loop after deployments ([b22a332](https://github.com/flightstrips/FlightStrips/commit/b22a3328c9c9159aaf37c5318c958e1ad758d02d))
* Ghost stands on cargo view removed ([058d8cf](https://github.com/flightstrips/FlightStrips/commit/058d8cf0c5637061fb10dea10e1ab8e4fdd8936f))
* ormalizes owned_sectors to [], resolves broken SEQ PLN view ([07576aa](https://github.com/flightstrips/FlightStrips/commit/07576aa3f7a99955aaab6fd517997e39e4d4b085))
* **stand:** default cargo view only for cargo stands ([03d6cf8](https://github.com/flightstrips/FlightStrips/commit/03d6cf8bf97b311328b2629d066d6b0df5198ab9))
* **startup:** align startup bay ordering with pushback ([91ecf41](https://github.com/flightstrips/FlightStrips/commit/91ecf410e61ca05125ab045582fc4180f8a1f021))
* **strips:** preserve top drop space in filled bays ([c01bf47](https://github.com/flightstrips/FlightStrips/commit/c01bf47d0c4d031e577887f817686e6d87d603f1))

## [0.34.1](https://github.com/flightstrips/FlightStrips/compare/frontend/v0.34.0...frontend/v0.34.1) (2026-05-03)


### Bug Fixes

* **cdm:** display CDM times with leading zeroes ([43c3e41](https://github.com/flightstrips/FlightStrips/commit/43c3e418d3cda45beb060d3c6b50565148085ea0))
* **strips:** display aircraft registration in flight plan dialog REG field ([d1d86b6](https://github.com/flightstrips/FlightStrips/commit/d1d86b64aaf42e7fb6f0ec8de1c3f094ffd8187f))

## [0.34.0](https://github.com/flightstrips/FlightStrips/compare/frontend/v0.33.0...frontend/v0.34.0) (2026-05-01)


### Features

* **strips:** gate frontend actions on active validation status ([be251cd](https://github.com/flightstrips/FlightStrips/commit/be251cd8c8c3e206df74d43a17e7c2e5a9a04a71))
* **strips:** send ready message when clicking TOBT on CLR and CLROK strips ([9fc009b](https://github.com/flightstrips/FlightStrips/commit/9fc009bbbbeaf022d47729cfe15301592b58e86a))


### Bug Fixes

* correct transfer cancellation initiator rendering and owned-strip ES arrival handover ([6a0429d](https://github.com/flightstrips/FlightStrips/commit/6a0429d95258a93e8f4a8eb8bab95b60589174ad))
* **frontend:** refresh clients after deployments ([79714af](https://github.com/flightstrips/FlightStrips/commit/79714af107995a1ab9914176790f60c96728bda4))
* **strips:** keep validation callsigns clickable ([e5bbb7d](https://github.com/flightstrips/FlightStrips/commit/e5bbb7d8c394272ca5f7dde4251a27960f624c2b))
* **strips:** show EOBT/CTOT divider based on CTOT presence ([7034d16](https://github.com/flightstrips/FlightStrips/commit/7034d16983cca38ed35f440bb5376120f9f8fb8e))

## [0.33.0](https://github.com/flightstrips/FlightStrips/compare/frontend/v0.32.0...frontend/v0.33.0) (2026-04-30)


### Features

* **strips:** add CLX dialogue validation ([6e9dac0](https://github.com/flightstrips/FlightStrips/commit/6e9dac0c8ed141cb33ec41246d00c2fcca812c5b))
* **strips:** add editable RNAV capability updates ([b38270e](https://github.com/flightstrips/FlightStrips/commit/b38270e523912442c60df23c8c61166fde1a3099))


### Bug Fixes

* **strips:** align CTOT divider placement ([69e7795](https://github.com/flightstrips/FlightStrips/commit/69e779586123feca19e1b0796a856de589fbcf69))
* **strips:** correct pushback chart controls ([9c2f227](https://github.com/flightstrips/FlightStrips/commit/9c2f2278669e05cde220fa68c6586b3a6971463c)), closes [#189](https://github.com/flightstrips/FlightStrips/issues/189)
* **strips:** improve CLX validation updates ([9362b27](https://github.com/flightstrips/FlightStrips/commit/9362b279d9a0871d9c54047d14005f012cd2e73b))
* **strips:** resize validation status highlights ([8ad7a71](https://github.com/flightstrips/FlightStrips/commit/8ad7a71c54ccaa65fda076fbb90549516d72468f)), closes [#186](https://github.com/flightstrips/FlightStrips/issues/186)
* **strips:** restore pushback direction button width ([c150b33](https://github.com/flightstrips/FlightStrips/commit/c150b33ace70daf3adf8665ca9b30f2b60543e1b)), closes [#189](https://github.com/flightstrips/FlightStrips/issues/189)
* **strips:** send SEQ startup transfers to AD owner ([b2f4232](https://github.com/flightstrips/FlightStrips/commit/b2f423298759bf4c720879cbc65012c55651f5af))
* **strips:** show divider above CTOT rows ([22c865a](https://github.com/flightstrips/FlightStrips/commit/22c865a098f3141cc9b1f1c185c40129f5c9bd98))

## [0.32.0](https://github.com/flightstrips/FlightStrips/compare/frontend/v0.31.1...frontend/v0.32.0) (2026-04-29)


### Features

* **strips:** add TWR+GND layout ([85b28a5](https://github.com/flightstrips/FlightStrips/commit/85b28a5e1d646e7e886dac6fa01fac78a5db6d72))


### Bug Fixes

* **strips:** restore touch strip dragging ([ba34674](https://github.com/flightstrips/FlightStrips/commit/ba346748cd178128fb52feeeb63170b481ebb127))

## [0.31.1](https://github.com/flightstrips/FlightStrips/compare/frontend/v0.31.0...frontend/v0.31.1) (2026-04-28)


### Bug Fixes

* correct lable on AD fro SAS traffic ([786570b](https://github.com/flightstrips/FlightStrips/commit/786570b4598e8c8b93839c3354e2873fdff5473f))
* inconsistency between SEQ PLN & EST. ([5fc7c85](https://github.com/flightstrips/FlightStrips/commit/5fc7c852b1cd2a0512bde10be83fc9fdfc6a6c2e))
* order of GW/GE on select screen ([be56652](https://github.com/flightstrips/FlightStrips/commit/be56652a56034e240de8ff70df64b922edd57ec5))
* **strips:** stabilize bay scrolling ([d8cad0d](https://github.com/flightstrips/FlightStrips/commit/d8cad0da24f5bf836513c9e24c3b3405f0a6e78b))


### Performance Improvements

* **strips:** batch EuroScope sync processing ([f1ee21f](https://github.com/flightstrips/FlightStrips/commit/f1ee21fbd64c1e76a820452238d72385d8638e5e))

## [0.31.0](https://github.com/flightstrips/FlightStrips/compare/frontend/v0.30.0...frontend/v0.31.0) (2026-04-26)


### Features

* **deploy:** prompt users to reload after deploys ([c49ed9f](https://github.com/flightstrips/FlightStrips/commit/c49ed9f6a228fb08f15858e56f72410691079a2b))


### Bug Fixes

* **dialogs:** scale remaining controller dialogs ([d38b9b3](https://github.com/flightstrips/FlightStrips/commit/d38b9b367e1612e82a6fdaf0a7ba3d5d608828e9))
* **strips:** limit runway-arr highlight to runway cell ([b8e07a9](https://github.com/flightstrips/FlightStrips/commit/b8e07a91e521623827fcf650dcb9ae87fdf454fb))
* **strips:** match ARR popup rows to final bays ([6348d45](https://github.com/flightstrips/FlightStrips/commit/6348d45b8e399a5e7b72a54d37df81f39f3234f9))
* **strips:** scale CLX dialogs with viewport ([ade3087](https://github.com/flightstrips/FlightStrips/commit/ade3087d131eede67ce60ddef408bc9c5d8636b2))
* **strips:** use responsive twy tactical widths ([7ae479e](https://github.com/flightstrips/FlightStrips/commit/7ae479e4d356e93d8f0b78a8c514ea6e2efe2429))

## [0.30.0](https://github.com/flightstrips/FlightStrips/compare/frontend/v0.29.2...frontend/v0.30.0) (2026-04-26)


### Features

* **strip:** route pushback strip to TaxiLwr when tower selects taxi route ([eefeeef](https://github.com/flightstrips/FlightStrips/commit/eefeeefefa06c0032a1fd912a92950324240de4e))


### Bug Fixes

* **layout:** use dvh for viewport-based heights ([4c5838d](https://github.com/flightstrips/FlightStrips/commit/4c5838da6120b111efb7084d7c446b9f781bd5f1))
* **strips:** block validation-locked interactions ([df03a55](https://github.com/flightstrips/FlightStrips/commit/df03a5512f4ba3cc196687fbf3fc70ad6fc23778))
* **strips:** clear arrival runway state on backward move ([b5b7f6c](https://github.com/flightstrips/FlightStrips/commit/b5b7f6cca3f7998e9627abb11e46a5c7e12e4fb5))
* **strips:** keep runway-cleared strips at top of runway bays ([d58dd3a](https://github.com/flightstrips/FlightStrips/commit/d58dd3a3eece1dc5d11b96e426be71be3e83c224))
* **strips:** show dropped SI state on stand ([d397fa9](https://github.com/flightstrips/FlightStrips/commit/d397fa9402709591c5ceccb13250b18797785f86))

## [0.29.2](https://github.com/flightstrips/FlightStrips/compare/frontend/v0.29.1...frontend/v0.29.2) (2026-04-25)


### Bug Fixes

* text color on dark mode ([cb6e97a](https://github.com/flightstrips/FlightStrips/commit/cb6e97a220c886d0ae26841ddce77be928b04edd))

## [0.29.1](https://github.com/flightstrips/FlightStrips/compare/frontend/v0.29.0...frontend/v0.29.1) (2026-04-25)


### Bug Fixes

* **strips:** allow force assume during validation ([8f4ff48](https://github.com/flightstrips/FlightStrips/commit/8f4ff485509501a2994f6256fd3cded33c5dcf20))
* **strips:** restore req armed flow ([07bd2fc](https://github.com/flightstrips/FlightStrips/commit/07bd2fcca260a8557ededff4a32b3d59acbb4145))

## [0.29.0](https://github.com/flightstrips/FlightStrips/compare/frontend/v0.28.0...frontend/v0.29.0) (2026-04-25)


### Features

* **strip:** open tower taxi map from pushback strip when release point is set ([6f929f5](https://github.com/flightstrips/FlightStrips/commit/6f929f55d4847df35a8eba9b60c325edc2248c1b))
* **transfer:** filter transfer window to controllers with flight strip sectors ([4f2780b](https://github.com/flightstrips/FlightStrips/commit/4f2780badc7dcdddf8648afde8b5e4b124d6814a))


### Bug Fixes

* **runway:** scope auto-confirm to same runway only ([1546ea8](https://github.com/flightstrips/FlightStrips/commit/1546ea85e370bb441d788f84d94783565c926f18))

## [0.28.0](https://github.com/flightstrips/FlightStrips/compare/frontend/v0.27.1...frontend/v0.28.0) (2026-04-25)


### Features

* duplicate squawk validation ([a556ebc](https://github.com/flightstrips/FlightStrips/commit/a556ebc6c71ba6456c8d184c122d7dd522987944))
* **frontend:** match validation status designs ([2d531de](https://github.com/flightstrips/FlightStrips/commit/2d531de0d38eb8682e23fefe32b251810dbb2aeb))
* **observer:** add read-only observer mode ([f919dc4](https://github.com/flightstrips/FlightStrips/commit/f919dc49a259610def9366037f4a8e8075d3c555))
* **plugin-sync:** alert runway config mismatches ([e0363ad](https://github.com/flightstrips/FlightStrips/commit/e0363ad35be80a47a2d96d90212916cfd02f274e))
* **validation:** add ctot validation ([e8380c9](https://github.com/flightstrips/FlightStrips/commit/e8380c9419062edab2453cdcd22beacd4020ecd7))
* **validation:** add custom pdc validation ([ea84795](https://github.com/flightstrips/FlightStrips/commit/ea847950d6e3ff992af005a2e0833557519c9cfc))
* **validation:** add invalid pdc validation ([607b354](https://github.com/flightstrips/FlightStrips/commit/607b35444f6a443cdba85200df0c27855a4ec59c))
* **validation:** add landing clearance validation ([61429e5](https://github.com/flightstrips/FlightStrips/commit/61429e5120d434a6727b02fb4f25172bc9ca9169))
* **validation:** add no-stand validation ([0d20fe4](https://github.com/flightstrips/FlightStrips/commit/0d20fe4bb62b13bd44d95af3d5e491b263e9f4cc))
* wrong squawk validation ([026a3cc](https://github.com/flightstrips/FlightStrips/commit/026a3cc1803b925367317c25ae712df3d3d484e4))


### Bug Fixes

* **auth:** prompt login after invalid refresh token ([ab9b7f2](https://github.com/flightstrips/FlightStrips/commit/ab9b7f2c74be4551d4c7207374dc02e99695b017))
* block departure strips in arrival bays ([535ef92](https://github.com/flightstrips/FlightStrips/commit/535ef92d0b90fff078fe16e3976591ee953e03ec))
* **coordination:** remove tag request confirm button ([b5444fe](https://github.com/flightstrips/FlightStrips/commit/b5444fee378a6a0fa1c9ea2284f8060790697eac))
* **frontend:** add map close buttons ([cf2d3a5](https://github.com/flightstrips/FlightStrips/commit/cf2d3a57f8b1337bf5649f2fe3f93bf2fac1dc46))
* **frontend:** confirm off-map requests ([f60274a](https://github.com/flightstrips/FlightStrips/commit/f60274ac7f5da2a7ea6dace0b9f7706bc683cd53))
* **frontend:** restore taxi arrival erase ([163e815](https://github.com/flightstrips/FlightStrips/commit/163e8154244ad74947ef52b3b7506a144dbd6638))
* **strips:** preserve startup pickup flow ([806df8c](https://github.com/flightstrips/FlightStrips/commit/806df8c2bc7adc30bf235b926a5095b84600f548))
* **strips:** restore validation styling cues ([4e9d844](https://github.com/flightstrips/FlightStrips/commit/4e9d8446997566845d70fe97cf288169daab53f3))
* **strips:** stabilize validation blinking ([8609789](https://github.com/flightstrips/FlightStrips/commit/8609789ce41729965fcf3eed1ac6b3c8602dae8a))

## [0.27.1](https://github.com/flightstrips/FlightStrips/compare/frontend/v0.27.0...frontend/v0.27.1) (2026-04-23)


### Bug Fixes

* **frontend:** prevent websocket token spam ([29cbadc](https://github.com/flightstrips/FlightStrips/commit/29cbadc3e201eacd797af9ee6baa96ee5335d4f1))

## [0.27.0](https://github.com/flightstrips/FlightStrips/compare/frontend/v0.26.0...frontend/v0.27.0) (2026-04-21)


### Features

* new metrics ([69aa8ef](https://github.com/flightstrips/FlightStrips/commit/69aa8ef1d7fef2e874b042e6f0ef5bb4bcb00274))

## [0.26.0](https://github.com/flightstrips/FlightStrips/compare/frontend/v0.25.0...frontend/v0.26.0) (2026-04-18)


### Features

* add validation status framework (task-146-00) ([222d7bb](https://github.com/flightstrips/FlightStrips/commit/222d7bbe605c2395c1f02f8dc7836e3fafc7b25d))

## [0.25.0](https://github.com/flightstrips/FlightStrips/compare/frontend/v0.24.1...frontend/v0.25.0) (2026-04-17)


### Features

* new froundend public site design ([555dae9](https://github.com/flightstrips/FlightStrips/commit/555dae9e3a1f64e1a209ac9de76ca58a3fb19c07))


### Bug Fixes

* build ([b7849d1](https://github.com/flightstrips/FlightStrips/commit/b7849d1c4246ea4735a30190b72e72de41ab49a1))

## [0.24.1](https://github.com/flightstrips/FlightStrips/compare/frontend/v0.24.0...frontend/v0.24.1) (2026-04-17)


### Bug Fixes

* add .gitattributes to enforce LF for Linux-executed files ([ae4a5d7](https://github.com/flightstrips/FlightStrips/commit/ae4a5d772b5a91f8d77535b9332332b9cda3c82a))

## [0.24.0](https://github.com/flightstrips/FlightStrips/compare/frontend/v0.23.0...frontend/v0.24.0) (2026-04-17)


### Features

* add web PDC flow ([237f75a](https://github.com/flightstrips/FlightStrips/commit/237f75a4fb7e50bf19580e54528b288a3f50531f))

## [0.23.0](https://github.com/flightstrips/FlightStrips/compare/frontend/v0.22.0...frontend/v0.23.0) (2026-04-16)


### Features

* open app button in ES ([76c9332](https://github.com/flightstrips/FlightStrips/commit/76c933217b5de374106e1d0c8c609e6505c729ae))
* top down coverage ([48ddb6e](https://github.com/flightstrips/FlightStrips/commit/48ddb6ed52e1a1848093437aeae86417b0d89bfb))

## [0.22.0](https://github.com/flightstrips/FlightStrips/compare/frontend/v0.21.1...frontend/v0.22.0) (2026-04-14)


### Features

* remove right-click menu ([75709d6](https://github.com/flightstrips/FlightStrips/commit/75709d6de46c8438738471c255a9c76adac4bdc5))

## [0.21.1](https://github.com/flightstrips/FlightStrips/compare/frontend/v0.21.0...frontend/v0.21.1) (2026-04-14)


### Bug Fixes

* missing scroll ([d91e8ef](https://github.com/flightstrips/FlightStrips/commit/d91e8ef11b634ae2033b84700964b14d3bab723c))

## [0.21.0](https://github.com/flightstrips/FlightStrips/compare/frontend/v0.20.0...frontend/v0.21.0) (2026-04-12)


### Features

* sync go around sound ([b4f6482](https://github.com/flightstrips/FlightStrips/commit/b4f64827dc7dd6dbbf42216c595bc64372030e6c))

## [0.20.0](https://github.com/flightstrips/FlightStrips/compare/frontend/v0.19.1...frontend/v0.20.0) (2026-04-11)


### Features

* Detect landing and move strip to TWY ARR when vacated ([a12892d](https://github.com/flightstrips/FlightStrips/commit/a12892d29032ff3b30a10df2a125cf27ae2ed1b6))
* erase heading, cleared altitude ([37c2360](https://github.com/flightstrips/FlightStrips/commit/37c236046edf6545ed5e35ca1f625561cfce7f73))


### Bug Fixes

* MRK Btn size ([254d8f8](https://github.com/flightstrips/FlightStrips/commit/254d8f89cb7ef5565d3b5bddca633d834650865a))
* remove commandbar buttom border ([5390b17](https://github.com/flightstrips/FlightStrips/commit/5390b179effde170b082802335868ee9ecd434fd))

## [0.19.1](https://github.com/flightstrips/FlightStrips/compare/frontend/v0.19.0...frontend/v0.19.1) (2026-04-07)


### Bug Fixes

* able to move when not owned ([605a05f](https://github.com/flightstrips/FlightStrips/commit/605a05f0691ade43842eef82acbc8745de2d1284))
* wrong callsign prefix for norwegian bay ([a727f1e](https://github.com/flightstrips/FlightStrips/commit/a727f1e68c75077b782a24b1848775ad757fd884))

## [0.19.0](https://github.com/flightstrips/FlightStrips/compare/frontend/v0.18.0...frontend/v0.19.0) (2026-03-31)


### Features

* cargo stands ([373a9c3](https://github.com/flightstrips/FlightStrips/commit/373a9c315a9ec5020faaeefb5a9dd35ea9d995ce))
* enable movement of tactical strips ([1528c8d](https://github.com/flightstrips/FlightStrips/commit/1528c8df2d968f15048ae1de46bd8566088acacf))


### Bug Fixes

* coordination of points ([89e40a2](https://github.com/flightstrips/FlightStrips/commit/89e40a2828d287f0fce150ebadf0d369ec649df8))
* CTOT display and TOBT color ([429f6be](https://github.com/flightstrips/FlightStrips/commit/429f6be1bef2b250ae65b9b53a079f57634a2fe5))
* only display PDC backend in certain bays ([42b2bbc](https://github.com/flightstrips/FlightStrips/commit/42b2bbc32c00b9f5e9efd14d2c65c545bd11c313))
* remove shadows from bay headers [#145](https://github.com/flightstrips/FlightStrips/issues/145) ([aedacfb](https://github.com/flightstrips/FlightStrips/commit/aedacfb90f1962b27f4c353dc7e82559e5fc5f53))
* style memaid popup ([e1f615d](https://github.com/flightstrips/FlightStrips/commit/e1f615d186f0f5d58f76690de86d77018e6a79cb))
* tactical strip length ([a8cb157](https://github.com/flightstrips/FlightStrips/commit/a8cb15709b2a5ab3beba3c875da58bf217f4cad3))
* taxi maps ([abe59b6](https://github.com/flightstrips/FlightStrips/commit/abe59b6670bc46337b93b7f548369c88673ea820))

## [0.18.0](https://github.com/flightstrips/FlightStrips/compare/frontend/v0.17.3...frontend/v0.18.0) (2026-03-29)


### Features

* add category type aicraft type ([d858a4f](https://github.com/flightstrips/FlightStrips/commit/d858a4f404a1d87d8bb2ff66b902cd8fd5d76d13))
* added web-pdc ([6fdc590](https://github.com/flightstrips/FlightStrips/commit/6fdc5904a91e51dd1d595983b0137d9adadb8379))
* Adjust EST view ([c2b607c](https://github.com/flightstrips/FlightStrips/commit/c2b607cc19c2e4348280ef6330ee1458187f5305))
* auto set altitude ([e0332a5](https://github.com/flightstrips/FlightStrips/commit/e0332a5abb15d001e36361a55b40e381cdb9bc5a))
* confirm delete strip ([cb4837c](https://github.com/flightstrips/FlightStrips/commit/cb4837c0fd1178204b5caf5291c2954bd6874120))


### Bug Fixes

* correct labels for TETW, GEGW ([6bce70a](https://github.com/flightstrips/FlightStrips/commit/6bce70a02a4eff81b5e4747bf1375694e445053f))
* missing ctot and missing pdc status color ([b035326](https://github.com/flightstrips/FlightStrips/commit/b03532604f74491617f8b4d26aff6e26180e321b))
* pdc text color ([d749ed7](https://github.com/flightstrips/FlightStrips/commit/d749ed791101b43631b59afbf8ede19c7fc4446f))
* reloading when moving strips from arr or startup ([15e4ea8](https://github.com/flightstrips/FlightStrips/commit/15e4ea875c50ded49acc08005129ae79bf9d5f43))
* scroll main pages and disable select for most page ([8a16ceb](https://github.com/flightstrips/FlightStrips/commit/8a16ceb68dddea5e31e6288423ae64604d469add))
* switch everything to view based sizes ([22b3eda](https://github.com/flightstrips/FlightStrips/commit/22b3eda9ef3f79054addb11d0bff1051dcca2f5b))
* use correct strip on GEGW view [#132](https://github.com/flightstrips/FlightStrips/issues/132) ([d11d7b3](https://github.com/flightstrips/FlightStrips/commit/d11d7b3c8ac0e3788b889f8d34b3c4ffc19dec1b))

## [0.17.3](https://github.com/flightstrips/FlightStrips/compare/frontend/v0.17.2...frontend/v0.17.3) (2026-03-28)


### Bug Fixes

* a third hotfix ([c952f43](https://github.com/flightstrips/FlightStrips/commit/c952f43641a34f9e3220fe9ec7ee4545d0c9a008))

## [0.17.2](https://github.com/flightstrips/FlightStrips/compare/frontend/v0.17.1...frontend/v0.17.2) (2026-03-28)


### Bug Fixes

* another hotfix ([273eaed](https://github.com/flightstrips/FlightStrips/commit/273eaedd48dc1be62a2eee873558fb7838549b80))

## [0.17.1](https://github.com/flightstrips/FlightStrips/compare/frontend/v0.17.0...frontend/v0.17.1) (2026-03-28)


### Bug Fixes

* touch hot-fix ([a87e4aa](https://github.com/flightstrips/FlightStrips/commit/a87e4aaa3dae15525384afe8b07dddf4cbac2eb6))

## [0.17.0](https://github.com/flightstrips/FlightStrips/compare/frontend/v0.16.1...frontend/v0.17.0) (2026-03-28)


### Features

* borders and shadows ([00bcc8c](https://github.com/flightstrips/FlightStrips/commit/00bcc8cacaffeb5344dc1085eafd64ced0cf0cbc))
* gaurd metar decoding behind S3 rating or higher ([e7bcf94](https://github.com/flightstrips/FlightStrips/commit/e7bcf94e4d57f9221001fd47d1466f20fbae7deb))
* missed approach ([c12e3b5](https://github.com/flightstrips/FlightStrips/commit/c12e3b503b46a04749245f967bf5296e6c4097f3))
* open FPL on all strips ([2c7dfec](https://github.com/flightstrips/FlightStrips/commit/2c7dfecb383e421674fe89fdb2f803860f29e8d8))
* Runway status ([3514fa6](https://github.com/flightstrips/FlightStrips/commit/3514fa6b7feae51b6db9044c7560c7d6318a841e))


### Bug Fixes

* bay colors ([6926e02](https://github.com/flightstrips/FlightStrips/commit/6926e023ef9b85e93894a1de4e85d7246eea8915))
* borders on bays ([e062850](https://github.com/flightstrips/FlightStrips/commit/e062850eef69400461a236661bddea520c931439))
* click point for callsign ([bdb6893](https://github.com/flightstrips/FlightStrips/commit/bdb6893f4ab47988b583c6786f9a2e1bbb184359))
* de-ice bay heights ([4b469a3](https://github.com/flightstrips/FlightStrips/commit/4b469a3ad29ed2a5d04fdcd4b2ee3277c4822437))
* header borders and shadows ([eee0486](https://github.com/flightstrips/FlightStrips/commit/eee048687f0dbb4da7e8af73eacd71306afcfb9f))
* SI unconcerned color ([3f44eff](https://github.com/flightstrips/FlightStrips/commit/3f44effbd4c4cd00968f5fe89ee2e2a58f0535fc))

## [0.16.1](https://github.com/flightstrips/FlightStrips/compare/frontend/v0.16.0...frontend/v0.16.1) (2026-03-27)


### Bug Fixes

* bay ordering ([d81cd5c](https://github.com/flightstrips/FlightStrips/commit/d81cd5c5bbffcfd4f40e5622b0674966b30edba9))
* bay ordering ([9c0c640](https://github.com/flightstrips/FlightStrips/commit/9c0c640eb55aecf306e249dea1b87469d1c82c2a))
* confirmed runway strips no longer turn red when new strip arrives ([bf87d57](https://github.com/flightstrips/FlightStrips/commit/bf87d57bfd6b6e373c1c237fa51bbd5af37473e2))
* Disable Callsign Selection in CLR DEL ([82c172f](https://github.com/flightstrips/FlightStrips/commit/82c172f5a42449f3518636348b28011e0e1ddc74))
* make command bar smaller ([2cec0f9](https://github.com/flightstrips/FlightStrips/commit/2cec0f94ec216f181ec4c94334943ffc380dff56))
* remove selection from non-cleared strips ([e351d36](https://github.com/flightstrips/FlightStrips/commit/e351d36eca060e753bff69e1191d09ed722d55e9))
* strip sizes ([26d2454](https://github.com/flightstrips/FlightStrips/commit/26d2454761a15538d4bf78356bbfb786862b501e))

## [0.16.0](https://github.com/flightstrips/FlightStrips/compare/frontend/v0.15.2...frontend/v0.16.0) (2026-03-24)


### Features

* Add PWA ([1239c3a](https://github.com/flightstrips/FlightStrips/commit/1239c3a1cf2f9e1fbeb43cdfd8d5f22244ea2778))

## [0.15.2](https://github.com/flightstrips/FlightStrips/compare/frontend/v0.15.1...frontend/v0.15.2) (2026-03-24)


### Bug Fixes

* only change layout first time ([9a95ac9](https://github.com/flightstrips/FlightStrips/commit/9a95ac93c8ca1459cc727ebfc4bde3595497fad8))

## [0.15.1](https://github.com/flightstrips/FlightStrips/compare/frontend/v0.15.0...frontend/v0.15.1) (2026-03-24)


### Bug Fixes

* use SI box component for all strips ([7e99857](https://github.com/flightstrips/FlightStrips/commit/7e998578e3989c5fa3374607355ffc1d54dd5cbc))

## [0.15.0](https://github.com/flightstrips/FlightStrips/compare/frontend/v0.14.1...frontend/v0.15.0) (2026-03-23)


### Features

* AD + AA views ([cca9e87](https://github.com/flightstrips/FlightStrips/commit/cca9e871ee6d11626e5c2afd87da2742d0ed16bc))
* highlight wrong squawks ([de7a780](https://github.com/flightstrips/FlightStrips/commit/de7a780cb6756637a23cf68fd0e51f1f85006677))
* Unconcerned strips ([c8ec0e0](https://github.com/flightstrips/FlightStrips/commit/c8ec0e09b8a13c57bd6eee7f72fe9c0b73876045))

## [0.14.1](https://github.com/flightstrips/FlightStrips/compare/frontend/v0.14.0...frontend/v0.14.1) (2026-03-22)


### Bug Fixes

* build problems ([063ce9e](https://github.com/flightstrips/FlightStrips/commit/063ce9eaeddc6d017da3f196fdce7a7cc137a4c9))

## [0.14.0](https://github.com/flightstrips/FlightStrips/compare/frontend/v0.13.1...frontend/v0.14.0) (2026-03-22)


### Features

* GEGW, commandbar + small fixes ([bf4d091](https://github.com/flightstrips/FlightStrips/commit/bf4d0910fc39baf35538b0b1da5d931f15963fc6))


### Bug Fixes

* atis ([63e0b23](https://github.com/flightstrips/FlightStrips/commit/63e0b230ba629365c2d63e9f68bcab866b8f5e97))
* display TWY on click point ([0037c9f](https://github.com/flightstrips/FlightStrips/commit/0037c9f37e6e46367c66da67b1ef8a076175357e))
* small fixes on GEGW view ([4516ad3](https://github.com/flightstrips/FlightStrips/commit/4516ad35c7e551c25281b05921c8e2f4509be41a))

## [0.13.1](https://github.com/flightstrips/FlightStrips/compare/frontend/v0.13.0...frontend/v0.13.1) (2026-03-22)


### Bug Fixes

* AAAD bay widths ([08e48dc](https://github.com/flightstrips/FlightStrips/commit/08e48dc923bb5262e52ff8cc52390ee9b090d757))
* AAAD headers view ([10609c7](https://github.com/flightstrips/FlightStrips/commit/10609c7b255965277783e5f5e8464aeab9ca91fc))
* AAAD TWY DEP strip design ([cf6899f](https://github.com/flightstrips/FlightStrips/commit/cf6899fc9af07ff0dcd42360615b2cdf4efeb8cf))
* minor ui improvements and twr taxi map ([6440a85](https://github.com/flightstrips/FlightStrips/commit/6440a8512ff73e73973d68e41b11e9efa99b826e))
* only render simple part of aircraft type ([df2635e](https://github.com/flightstrips/FlightStrips/commit/df2635ec670c42a8dcf3dceb12c718b7c32fc879))

## [0.13.0](https://github.com/flightstrips/FlightStrips/compare/frontend/v0.12.0...frontend/v0.13.0) (2026-03-20)


### Features

* add force assume strip command ([f3c68a9](https://github.com/flightstrips/FlightStrips/commit/f3c68a920aed45662a749032eee66a33abdcce87))
* add non-dismissable layout chooser screen ([29beb55](https://github.com/flightstrips/FlightStrips/commit/29beb55a0d4071ed738b810df58dd2be8ccdabe3))
* Adde AHDG dropdown and updated store ([2890d2e](https://github.com/flightstrips/FlightStrips/commit/2890d2e947f84209cc8c10cc81dcbfb9c09f99fb))
* Added ALT dropdown & updated store ([0ab16ba](https://github.com/flightstrips/FlightStrips/commit/0ab16ba363beb92beacd353f4b911836c8da506f))
* Correct PDC ([8930e27](https://github.com/flightstrips/FlightStrips/commit/8930e27512f251c756ce38395989be0f2a5666c5))
* Create IFR / VFR flightplan ([07a158b](https://github.com/flightstrips/FlightStrips/commit/07a158b4fc96059fcf77e3002f1ea517f914c443))
* enforce strip ownership when moving strips ([2fb702d](https://github.com/flightstrips/FlightStrips/commit/2fb702df44cbc011655a7b88dca167743c2918d1))
* gate frontend connections behind active euroscope client ([4f06f3d](https://github.com/flightstrips/FlightStrips/commit/4f06f3dae917c312bfff3f5be95453014994e07c))
* Pull ATIS if available ([92fa0b2](https://github.com/flightstrips/FlightStrips/commit/92fa0b22e75f3f8ace6501785d23c645a6dba76b))
* Request strips ([a9d1a46](https://github.com/flightstrips/FlightStrips/commit/a9d1a46407e75708e0b3f35776672bbb7b8e4771))
* right-click ([e23e8a2](https://github.com/flightstrips/FlightStrips/commit/e23e8a2afdef6bbc9b0732390a511be250385221))
* **sids:** source available SIDs from EuroScope sync event ([43a1f1f](https://github.com/flightstrips/FlightStrips/commit/43a1f1f6eaa82bbb854a4967f7a5bf8e5705e8bd))
* Simulate CDM ([8999c0e](https://github.com/flightstrips/FlightStrips/commit/8999c0e6f743f238080354af96daa7d7e793de92))
* veiw flightplan ([30102dc](https://github.com/flightstrips/FlightStrips/commit/30102dc97d51b4b3bc0b0dceb512518fdde0a945))


### Bug Fixes

* able to move non-owned strip ([6f18fba](https://github.com/flightstrips/FlightStrips/commit/6f18fba7ec71ddfdbfc7634e1562240e6ff2aa80))
* allow frontend to wait for ES connection ([c4641ea](https://github.com/flightstrips/FlightStrips/commit/c4641eaeee43ca08619cbc401a611e707b3afd1b))
* border colors ([1626539](https://github.com/flightstrips/FlightStrips/commit/162653969e50940a1d0ecca767723fbb0309050a))
* broadcast bulk bay event on strip sequence recalculation ([2e1c0ca](https://github.com/flightstrips/FlightStrips/commit/2e1c0ca091ffedb092c214bb68ae638c966ce92c))
* CDM colors ([7c26519](https://github.com/flightstrips/FlightStrips/commit/7c26519457a9143167ee899016d85ab61b58e3ea))
* correct bay names ([fc1f085](https://github.com/flightstrips/FlightStrips/commit/fc1f085ea3318359d7c83feff67c0c144d53900c))
* disingenuous between FP and no FP ([aa87d4f](https://github.com/flightstrips/FlightStrips/commit/aa87d4f39661a2286cee90e09d647af10b7a5cd1))
* force assume ([de96249](https://github.com/flightstrips/FlightStrips/commit/de9624995a38ecbf11a0301d3325943368570798))
* handle errors on backend and frontend ([a8cda2a](https://github.com/flightstrips/FlightStrips/commit/a8cda2a610f2980efa5e42a56f6d4f24eda77649))
* lint issues ([5d27cd2](https://github.com/flightstrips/FlightStrips/commit/5d27cd2fce95ecba3981f290111b6ae50ddfb1bd))
* tactical strip size ([e3ad819](https://github.com/flightstrips/FlightStrips/commit/e3ad819b4419fb26acbb51ab072991f47b7d10e6))
* unknown layout screen ([c1d227d](https://github.com/flightstrips/FlightStrips/commit/c1d227d05b9a19d8dd47e9d47276d996f5efbc9f))
* wrong strip color for stand bay ([049bcf4](https://github.com/flightstrips/FlightStrips/commit/049bcf4e65afd1f30768bbb96cd8bae08940d6c5))

## [0.12.0](https://github.com/flightstrips/FlightStrips/compare/frontend/v0.11.1...frontend/v0.12.0) (2026-03-15)


### Features

* Added sid selection mockup in flightplan view ([374574d](https://github.com/flightstrips/FlightStrips/commit/374574dbbb9566ea7d2dfccdad34d42189dc777c))
* Added UX feedback for new SSR codes ([f22f4c3](https://github.com/flightstrips/FlightStrips/commit/f22f4c35279ef8c10c4372eb1e3d5e4018bb348a))
* flightplan dialog, stand change is now possible ([bc73d65](https://github.com/flightstrips/FlightStrips/commit/bc73d657eaa3d863fa8812e4105d8db2d88d72f9))
* refactored ATIS ([c2a2fa2](https://github.com/flightstrips/FlightStrips/commit/c2a2fa2a8fd42580ce4a15730f401b330acac93f))


### Bug Fixes

* refactor sid selector ([10bbfe5](https://github.com/flightstrips/FlightStrips/commit/10bbfe5a2a11c13e03a49f8bfe970201c451a7c8))
* Runway dialog box fonts ([4a4cc30](https://github.com/flightstrips/FlightStrips/commit/4a4cc3026652393bcd69dd0b0af7f349274c22c8))

## [0.11.1](https://github.com/flightstrips/FlightStrips/compare/frontend/v0.11.0...frontend/v0.11.1) (2026-03-15)


### Bug Fixes

* build again ([ab47d3a](https://github.com/flightstrips/FlightStrips/commit/ab47d3abc83d71080460e6e441ab2a9e7f46ba41))
* build and lint problems ([15fb5e4](https://github.com/flightstrips/FlightStrips/commit/15fb5e4fa0766d463d8f85decf1092c143efb1cc))
* Vatsim auth ([95993da](https://github.com/flightstrips/FlightStrips/commit/95993da6755b263eb18c3b75fec1ccb3c6120302))

## [0.11.0](https://github.com/flightstrips/FlightStrips/compare/frontend/v0.10.0...frontend/v0.11.0) (2026-03-14)


### Features

* Added favicon ([116a163](https://github.com/flightstrips/FlightStrips/commit/116a163d03ee22f0e9ebf4766afb518959da11a1))

## [0.10.0](https://github.com/flightstrips/FlightStrips/compare/frontend/v0.9.0...frontend/v0.10.0) (2026-03-14)


### Features

* added darkmode for the web page ([182f68e](https://github.com/flightstrips/FlightStrips/commit/182f68e964ad47bfbc2c002d2c192e7babe30333))

## [0.9.0](https://github.com/flightstrips/FlightStrips/compare/frontend/v0.8.0...frontend/v0.9.0) (2026-03-14)


### Features

* push site ([67d0d3f](https://github.com/flightstrips/FlightStrips/commit/67d0d3fc7d3969d2ac9b822fa40d646ef697a5b2))

## [0.8.0](https://github.com/flightstrips/FlightStrips/compare/frontend/v0.7.0...frontend/v0.8.0) (2026-03-14)


### Features

* Allow assuming strip with no owner ([eabca16](https://github.com/flightstrips/FlightStrips/commit/eabca16e641e60fc8d75f6b363b2af5c3f721a0c))
* Assign runway ([1c21816](https://github.com/flightstrips/FlightStrips/commit/1c21816cd0ed25407964d70a1bd7991c0be0175c))
* Controller changes ([0052835](https://github.com/flightstrips/FlightStrips/commit/00528350aff4da5d719e4c7f9fa9a1ea74751074))
* proactive token refresh based on JWT expiry ([f956034](https://github.com/flightstrips/FlightStrips/commit/f9560342d7c8021df8ce19288442d06b0a7f0837))
* Runway arrival ([a5d4044](https://github.com/flightstrips/FlightStrips/commit/a5d4044f17be50b3f1867d417c4381b164f11676))
* Runway clearence ([138c40a](https://github.com/flightstrips/FlightStrips/commit/138c40a5a1ee36bd5f57df481de39bb173f48965))
* select stand ([82f0890](https://github.com/flightstrips/FlightStrips/commit/82f0890621b9afc3aa1c105fdb919fc22632cbac))
* Unexpected changes highlight ([f8afab8](https://github.com/flightstrips/FlightStrips/commit/f8afab868df4637a0ec345f1a8c3311ccfa7a6b5))
* UPR+LWR TWY DEP ([6115e59](https://github.com/flightstrips/FlightStrips/commit/6115e59cc15d5acbaae518f81bc5656a6991e02c))


### Bug Fixes

* add missing email contact ([a69844c](https://github.com/flightstrips/FlightStrips/commit/a69844c41613fc9e1cf6d6df22566bd9c2b8f944))
* move strip to correct twy dep when setting taxi point ([5367572](https://github.com/flightstrips/FlightStrips/commit/53675720caed9c13153d13a5fc7207a8f4b8b146))
* next controllor ([7798394](https://github.com/flightstrips/FlightStrips/commit/7798394e08ffbffe5fa8c3ee3e06674236bf8273))
* online / offline messages ([e367ea1](https://github.com/flightstrips/FlightStrips/commit/e367ea1a48eb9c8c42f581e02a6d7b457b6e1d12))

## [0.7.0](https://github.com/flightstrips/FlightStrips/compare/frontend/v0.6.0...frontend/v0.7.0) (2026-03-12)


### Features

* Runway holding points ([b8dd6f0](https://github.com/flightstrips/FlightStrips/commit/b8dd6f06928a68bf662ad388a0d00678f409be58))

## [0.6.0](https://github.com/flightstrips/FlightStrips/compare/frontend/v0.5.0...frontend/v0.6.0) (2026-03-12)


### Features

* add HP/TWY column to push strip and fix split display in taxi dep strip ([526dbdb](https://github.com/flightstrips/FlightStrips/commit/526dbdb04aac14eb3a5cdf9470ee0865eeffa767))
* controller online/offline grace period and broadcast notifications ([a901d0d](https://github.com/flightstrips/FlightStrips/commit/a901d0d9d19557365beac24c741722fc3c83895b))
* dynamic active/inactive CLR/DEL panel based on controller online status ([663dc14](https://github.com/flightstrips/FlightStrips/commit/663dc1424b17f74316a2ef13fb8a6e2cdff8a85e))
* handle unknown layout with chooser dialog ([f0c37b1](https://github.com/flightstrips/FlightStrips/commit/f0c37b15e920520923af56d4a55af7aa4b78df45))
* push METAR from backend via atis_update event ([aa02a09](https://github.com/flightstrips/FlightStrips/commit/aa02a09cdc9c69d325dcd38e99e952a9f49d5dae))
* show release point in push strip stand cell ([1826b60](https://github.com/flightstrips/FlightStrips/commit/1826b609beaf32018d819dcd5a447f06757bbe16))
* strip selection and click-to-move bay transfer ([b1d383e](https://github.com/flightstrips/FlightStrips/commit/b1d383e86e6c42aaa1c116ebc55b8960e2815e4d))


### Bug Fixes

* address post-032-044 review feedback ([cbf0714](https://github.com/flightstrips/FlightStrips/commit/cbf0714324b0263f76052d38d84e2984b6ebfdbf))
* Build errors ([502b900](https://github.com/flightstrips/FlightStrips/commit/502b900ddfc99797d5bca50255d89a6e9e0e32d7))
* Correctly set eihter TWY or HP ([27b3c8d](https://github.com/flightstrips/FlightStrips/commit/27b3c8d897e5f224ae3ad800edbbb413b83cef44))
* distinguish clearance limits from holding points in taxi map ([40defaf](https://github.com/flightstrips/FlightStrips/commit/40defaf6de0db7098754d9216f952d06bebcccdb))
* Incorrect detection of CTWR ([6962d5a](https://github.com/flightstrips/FlightStrips/commit/6962d5a7913ec99401bda78e2903464590079f8a))
* Remove 'pr' from holding point ([0bcbfad](https://github.com/flightstrips/FlightStrips/commit/0bcbfada7f41b664038956d0c34abc2044684241))
* use section (DEL/GND/TWR) instead of frequency strings in frontend controller hooks ([2579523](https://github.com/flightstrips/FlightStrips/commit/25795236b198510c6f0dc8b3251843f290c748c4))

## [0.5.0](https://github.com/flightstrips/FlightStrips/compare/frontend/v0.4.0...frontend/v0.5.0) (2026-03-08)


### Features

* new public site ([41563b6](https://github.com/flightstrips/FlightStrips/commit/41563b66ef6338f8ae43e57100f4d6c45ad1ad1d))

## [0.4.0](https://github.com/flightstrips/FlightStrips/compare/frontend/v0.3.0...frontend/v0.4.0) (2026-03-08)


### Features

* More strip designs ([4117ceb](https://github.com/flightstrips/FlightStrips/commit/4117cebb175d692f2a87252d5250b04326352833))

## [0.3.0](https://github.com/flightstrips/FlightStrips/compare/frontend/v0.2.0...frontend/v0.3.0) (2026-03-08)


### Features

* Auto layout and adjust privacy page ([5a424cb](https://github.com/flightstrips/FlightStrips/commit/5a424cb3616637be9017cddb96cc516e331d9766))
* EST View ([e715a81](https://github.com/flightstrips/FlightStrips/commit/e715a8115fc99a0fd5d245f1d3e7fc6f867167f3))

## [0.2.0](https://github.com/flightstrips/FlightStrips/compare/frontend/v0.1.0...frontend/v0.2.0) (2026-03-07)


### Features

* Add CDM colors ([096b2ac](https://github.com/flightstrips/FlightStrips/commit/096b2acabe1caee1b6c8f1176754d5552499d4bc))

## 0.1.0 (2026-03-07)


### Features

* Add basic CDM implentation ([146de8c](https://github.com/flightstrips/FlightStrips/commit/146de8c4d38f9aaa5958372264d3d86fc57c63b8))
* global release ([33b3d8e](https://github.com/flightstrips/FlightStrips/commit/33b3d8e73cc66f18b2aaba2e47756186625feeab))
* Implment basic PDC ([#72](https://github.com/flightstrips/FlightStrips/issues/72)) ([55010f5](https://github.com/flightstrips/FlightStrips/commit/55010f540b97bf3e84cdd5c0f25339d07f8f9184))
* Support release points ([41d964e](https://github.com/flightstrips/FlightStrips/commit/41d964eae2c18d6386b292dccfd251961b31bf4f))
