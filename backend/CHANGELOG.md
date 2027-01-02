# Changelog

## [3.25.2](https://github.com/flightstrips/FlightStrips/compare/backend/v3.25.1...backend/v3.25.2) (2027-01-02)


### Bug Fixes

* **metrics:** bound playback session labels on additive metrics ([#1681](https://github.com/flightstrips/FlightStrips/issues/1681)) ([ed6370d](https://github.com/flightstrips/FlightStrips/commit/ed6370d35e86ab8faf8717d81ba295d20d707131))
* **metrics:** bound WebSocket queue and completion latency series ([#1679](https://github.com/flightstrips/FlightStrips/issues/1679)) ([4cf146c](https://github.com/flightstrips/FlightStrips/commit/4cf146c14ce1e8e10f7ec17f95969d506169f838))
* **metrics:** reduce redundant WebSocket payload size series ([#1680](https://github.com/flightstrips/FlightStrips/issues/1680)) ([6f30da0](https://github.com/flightstrips/FlightStrips/commit/6f30da0c2da3f06e0a46025353068d525b45303e))

## [3.25.1](https://github.com/flightstrips/FlightStrips/compare/backend/v3.25.0...backend/v3.25.1) (2027-01-02)


### Bug Fixes

* **aman:** prefer older feasible holders after controller edits ([#1608](https://github.com/flightstrips/FlightStrips/issues/1608)) ([d2b0f2d](https://github.com/flightstrips/FlightStrips/commit/d2b0f2d5cf8a6c0bb700024f1eb8a4fe9eb35092))
* **aman:** prefer older holders across feasible automatic gaps ([#1607](https://github.com/flightstrips/FlightStrips/issues/1607)) ([4d90aa1](https://github.com/flightstrips/FlightStrips/commit/4d90aa145f282829304403a2f66fed254632bd0b))
* **aman:** preserve feasible positions when swapping established holders ([#1633](https://github.com/flightstrips/FlightStrips/issues/1633)) ([47ff21c](https://github.com/flightstrips/FlightStrips/commit/47ff21c225302cce573310e0900e6823408f3711)), refs [#1628](https://github.com/flightstrips/FlightStrips/issues/1628)
* **aman:** recover late arrival estimates after sustained earlier predictions ([#1631](https://github.com/flightstrips/FlightStrips/issues/1631)) ([7c2341e](https://github.com/flightstrips/FlightStrips/commit/7c2341eb088d7d45cc6067c210024dc1ef750add)), refs [#1626](https://github.com/flightstrips/FlightStrips/issues/1626)
* **aman:** retain validated navigation data between AIRAC updates ([#1634](https://github.com/flightstrips/FlightStrips/issues/1634)) ([9d9413a](https://github.com/flightstrips/FlightStrips/commit/9d9413ab04034485fbd77946f1facc7d0caf40d1)), refs [#1629](https://github.com/flightstrips/FlightStrips/issues/1629)
* **aman:** revalidate late automatic slots against free runway capacity ([#1632](https://github.com/flightstrips/FlightStrips/issues/1632)) ([e021f5a](https://github.com/flightstrips/FlightStrips/commit/e021f5a98ae987dc67a7d40a9688c81ab1634c70)), refs [#1627](https://github.com/flightstrips/FlightStrips/issues/1627)
* **navigation:** keep the last working AIRAC pair during partial updates ([#1636](https://github.com/flightstrips/FlightStrips/issues/1636)) ([0ea9ba8](https://github.com/flightstrips/FlightStrips/commit/0ea9ba8ab930a87a9048227d3aa582b41e9bfacf)), refs [#1635](https://github.com/flightstrips/FlightStrips/issues/1635)
* **stand:** stop repeated updates for unchanged AMAN arrival times ([#1625](https://github.com/flightstrips/FlightStrips/issues/1625)) ([47b08c1](https://github.com/flightstrips/FlightStrips/commit/47b08c1f4442570451c810c328df16efda459d78))

## [3.25.0](https://github.com/flightstrips/FlightStrips/compare/backend/v3.24.0...backend/v3.25.0) (2027-01-01)


### Features

* **playback:** keep radio audio with saved sessions ([#1661](https://github.com/flightstrips/FlightStrips/issues/1661)) ([1732f24](https://github.com/flightstrips/FlightStrips/commit/1732f24e2e91a605604af5be8b156693c153f08e))
* **playback:** upload radio audio when the controller chooses it ([#1663](https://github.com/flightstrips/FlightStrips/issues/1663)) ([5c42627](https://github.com/flightstrips/FlightStrips/commit/5c42627519c6ed0aa26d5ac408d0abeac9bbe261))

## [3.24.0](https://github.com/flightstrips/FlightStrips/compare/backend/v3.23.2...backend/v3.24.0) (2027-01-01)


### Features

* **playback:** keep unsaved sessions until their controller decides ([#1649](https://github.com/flightstrips/FlightStrips/issues/1649)) ([c7a3536](https://github.com/flightstrips/FlightStrips/commit/c7a353636ef3ed4cc050c37e7af0e620ad464576))

## [3.23.2](https://github.com/flightstrips/FlightStrips/compare/backend/v3.23.1...backend/v3.23.2) (2026-12-31)


### Bug Fixes

* **cdm:** stop automatic timing adjustments from locking pilots' flight plans ([#1641](https://github.com/flightstrips/FlightStrips/issues/1641)) ([61708b3](https://github.com/flightstrips/FlightStrips/commit/61708b38df6a5a2dc50d5dbe92de7d3a474dad88))
* **session:** keep EKBI available when a foreign controller shares its frequency ([#1599](https://github.com/flightstrips/FlightStrips/issues/1599)) ([2971382](https://github.com/flightstrips/FlightStrips/commit/2971382ebddfabfa4ba311d7db98473592daffca))

## [3.23.1](https://github.com/flightstrips/FlightStrips/compare/backend/v3.23.0...backend/v3.23.1) (2026-12-29)


### Bug Fixes

* **navigation:** update Danish airport data to AIRAC 2613 ([#1621](https://github.com/flightstrips/FlightStrips/issues/1621)) ([4ddf04b](https://github.com/flightstrips/FlightStrips/commit/4ddf04bb3ba86d468b6890a1d00baf75b4ccab8d)), refs [#1613](https://github.com/flightstrips/FlightStrips/issues/1613)
* **session:** recognize the published Kastrup Final callsign ([#1622](https://github.com/flightstrips/FlightStrips/issues/1622)) ([7a962c7](https://github.com/flightstrips/FlightStrips/commit/7a962c750bf2638a3d31357480e8c8daef77f1d4)), refs [#1614](https://github.com/flightstrips/FlightStrips/issues/1614)

## [3.23.0](https://github.com/flightstrips/FlightStrips/compare/backend/v3.22.0...backend/v3.23.0) (2026-12-26)


### Features

* **aman:** project the committed EKCH sequence into MAESTRO feeder guidance ([#1580](https://github.com/flightstrips/FlightStrips/issues/1580)) ([fefae7d](https://github.com/flightstrips/FlightStrips/commit/fefae7de03928da5c08508333b705149808f5070))
* **aman:** serve live EKCH guidance for native TopSky by default ([#1581](https://github.com/flightstrips/FlightStrips/issues/1581)) ([6337ea9](https://github.com/flightstrips/FlightStrips/commit/6337ea94b696d1131acc1dafa702dc8ffcdf2e40))

## [3.22.0](https://github.com/flightstrips/FlightStrips/compare/backend/v3.21.0...backend/v3.22.0) (2026-12-26)


### Features

* **playback:** keep each controller's recording choice on the server ([#1592](https://github.com/flightstrips/FlightStrips/issues/1592)) ([2123fd9](https://github.com/flightstrips/FlightStrips/commit/2123fd99f8b1a5639ae82e2202dc8d398bb6787b))


### Bug Fixes

* **playback:** stop keeping activity that belongs to no recording ([#1591](https://github.com/flightstrips/FlightStrips/issues/1591)) ([cf36b2b](https://github.com/flightstrips/FlightStrips/commit/cf36b2b340ba78c457badc6e6b8fbc96f1de6960))

## [3.21.0](https://github.com/flightstrips/FlightStrips/compare/backend/v3.20.0...backend/v3.21.0) (2026-12-26)


### Features

* **aman:** let FMP adjust arrival spacing by wake category pair ([#1516](https://github.com/flightstrips/FlightStrips/issues/1516)) ([a67f3b9](https://github.com/flightstrips/FlightStrips/commit/a67f3b9037361c90ac8a4e8320eb279adc59a311)), refs [#1510](https://github.com/flightstrips/FlightStrips/issues/1510)
* **aman:** publish multiple runway sequence moves together ([#1518](https://github.com/flightstrips/FlightStrips/issues/1518)) ([1d0b625](https://github.com/flightstrips/FlightStrips/commit/1d0b625e4de538d911637211c727b44f3f96e637))
* **playback:** keep older sessions in cheaper storage ([#1576](https://github.com/flightstrips/FlightStrips/issues/1576)) ([244faca](https://github.com/flightstrips/FlightStrips/commit/244facaee079cc2ad7ef3ea87b06e8ac77839ad6))
* **playback:** let every signed-in controller request session access ([#1567](https://github.com/flightstrips/FlightStrips/issues/1567)) ([10d2d23](https://github.com/flightstrips/FlightStrips/commit/10d2d23dd9e42f7d2f09b3e3c9cc177ffaf53175))
* **playback:** remove recorded sessions after 365 days ([#1574](https://github.com/flightstrips/FlightStrips/issues/1574)) ([d961696](https://github.com/flightstrips/FlightStrips/commit/d9616964694cf203d6a93899567ec13d85c9f565))
* **playback:** time-limit access to other controllers' sessions ([#1566](https://github.com/flightstrips/FlightStrips/issues/1566)) ([4247d52](https://github.com/flightstrips/FlightStrips/commit/4247d5279b414c0d7efc500cae4b1b69e6ecf0ba))


### Bug Fixes

* **aman:** accept swaps across unrelated sequence revisions ([#1515](https://github.com/flightstrips/FlightStrips/issues/1515)) ([c649df2](https://github.com/flightstrips/FlightStrips/commit/c649df218d0e06ae4f812e9c9df446fbeb4669a8))
* **aman:** advance eligible arrivals after aircraft removal ([#1499](https://github.com/flightstrips/FlightStrips/issues/1499)) ([3164a73](https://github.com/flightstrips/FlightStrips/commit/3164a73350a9715423d0b12d1b0e8e5833a5be82)), refs [#1495](https://github.com/flightstrips/FlightStrips/issues/1495)
* **aman:** advance established hold leads into unused landing intervals ([#1530](https://github.com/flightstrips/FlightStrips/issues/1530)) ([dc59861](https://github.com/flightstrips/FlightStrips/commit/dc5986192cadafde719dd062b9ec5293ab3bb873))
* **aman:** allow arrival rate increases when the existing order is blocked ([#1504](https://github.com/flightstrips/FlightStrips/issues/1504)) ([052c4e3](https://github.com/flightstrips/FlightStrips/commit/052c4e3d7412ea872b604293571e6c51356f5052)), refs [#1503](https://github.com/flightstrips/FlightStrips/issues/1503)
* **aman:** allow feasible swaps when the current order cannot be recalculated ([#1498](https://github.com/flightstrips/FlightStrips/issues/1498)) ([b8c4780](https://github.com/flightstrips/FlightStrips/commit/b8c4780d77a624c60d16382f400e8a6f9f7c05e1)), refs [#1493](https://github.com/flightstrips/FlightStrips/issues/1493)
* **aman:** alternate STARs after controller moves with up to 30 seconds of extra spacing ([#1501](https://github.com/flightstrips/FlightStrips/issues/1501)) ([1942ad7](https://github.com/flightstrips/FlightStrips/commit/1942ad7cfa8d3604feb06b1d544c91838b1b13bf)), refs [#1494](https://github.com/flightstrips/FlightStrips/issues/1494)
* **aman:** fill reachable gaps across previously ordered arrivals ([#1528](https://github.com/flightstrips/FlightStrips/issues/1528)) ([def24f2](https://github.com/flightstrips/FlightStrips/commit/def24f235a61240a284a05dd144c0c3b93aa6153))
* **aman:** keep unrelated arrivals movable after a go-around ([#1497](https://github.com/flightstrips/FlightStrips/issues/1497)) ([a891559](https://github.com/flightstrips/FlightStrips/commit/a8915591949b0016c4f49bbc4f17a975069df0dd)), refs [#1492](https://github.com/flightstrips/FlightStrips/issues/1492)
* **aman:** limit avoidable hold release delays after controller edits ([#1527](https://github.com/flightstrips/FlightStrips/issues/1527)) ([4751c8a](https://github.com/flightstrips/FlightStrips/commit/4751c8a4320609f02fbf958f058b211e43962e4b))
* **aman:** preserve feasible slots when restoring holding order ([#1529](https://github.com/flightstrips/FlightStrips/issues/1529)) ([ad63c97](https://github.com/flightstrips/FlightStrips/commit/ad63c975043ae2f12c9c0ba0951e293ca7b67af5))
* **aman:** prioritize hold clearances over ordinary arrivals across STARs ([#1513](https://github.com/flightstrips/FlightStrips/issues/1513)) ([d1b7da8](https://github.com/flightstrips/FlightStrips/commit/d1b7da8ca4ca949d44bff2f62e230ae09524c744)), refs [#1509](https://github.com/flightstrips/FlightStrips/issues/1509)
* **aman:** respect committed holding releases when swapping arrivals ([#1502](https://github.com/flightstrips/FlightStrips/issues/1502)) ([3f834cd](https://github.com/flightstrips/FlightStrips/commit/3f834cd375dd1a8ca335e630e9008943f2b033f4)), refs [#1496](https://github.com/flightstrips/FlightStrips/issues/1496)
* **aman:** restore eligible arrivals when another flight blocks resequencing ([#1508](https://github.com/flightstrips/FlightStrips/issues/1508)) ([2663476](https://github.com/flightstrips/FlightStrips/commit/2663476fefe59b1b0942c4bd6139a3eca17bf7fe)), refs [#1505](https://github.com/flightstrips/FlightStrips/issues/1505)
* **aman:** revalidate overdue releases on observed holding re-entry ([#1526](https://github.com/flightstrips/FlightStrips/issues/1526)) ([5c81b71](https://github.com/flightstrips/FlightStrips/commit/5c81b7153990af46fb485753d625a0b45c1bc757))
* **playback:** stop stored session activity from filling the database ([#1565](https://github.com/flightstrips/FlightStrips/issues/1565)) ([c2fa943](https://github.com/flightstrips/FlightStrips/commit/c2fa943a41a140e26e22d26e72f26e9c54a4e9f4))
* **strip:** refresh the next controller after a transfer is rejected or cancelled ([#1549](https://github.com/flightstrips/FlightStrips/issues/1549)) ([4dd91f1](https://github.com/flightstrips/FlightStrips/commit/4dd91f1c721758cf95054472e0fd7d7af7d9bfbd)), refs [#1548](https://github.com/flightstrips/FlightStrips/issues/1548)
* **strip:** show the tower for an arrival's assigned runway as next frequency ([#1545](https://github.com/flightstrips/FlightStrips/issues/1545)) ([3c50096](https://github.com/flightstrips/FlightStrips/commit/3c500964abf83cbfb6a8695efbd2836848390cb8)), refs [#1544](https://github.com/flightstrips/FlightStrips/issues/1544)

## [3.20.0](https://github.com/flightstrips/FlightStrips/compare/backend/v3.19.2...backend/v3.20.0) (2026-12-21)


### Features

* **aman:** browse and manage aircraft outside the timeline ([#1480](https://github.com/flightstrips/FlightStrips/issues/1480)) ([8a9b4de](https://github.com/flightstrips/FlightStrips/commit/8a9b4defc5f741205d0b4936c4be26b563561d45))
* **aman:** preview and insert a one-slot gap from the aircraft menu ([#1484](https://github.com/flightstrips/FlightStrips/issues/1484)) ([6c5794c](https://github.com/flightstrips/FlightStrips/commit/6c5794c286c9031af160df7497a62c7bf76bbb6a)), refs [#1471](https://github.com/flightstrips/FlightStrips/issues/1471)
* **aman:** review and manage runway capacity in one dialog ([#1481](https://github.com/flightstrips/FlightStrips/issues/1481)) ([9fef34b](https://github.com/flightstrips/FlightStrips/commit/9fef34b91f4dde7f08334b6af6a55b3093b955e5))


### Bug Fixes

* **aman:** keep displaced arrivals behind an active runway gap on refresh ([#1483](https://github.com/flightstrips/FlightStrips/issues/1483)) ([7e4e9ea](https://github.com/flightstrips/FlightStrips/commit/7e4e9eaa075c3a24543385afd0b0a9774f464b29)), refs [#1472](https://github.com/flightstrips/FlightStrips/issues/1472)
* **aman:** resequence arrivals after a strip missed approach ([#1479](https://github.com/flightstrips/FlightStrips/issues/1479)) ([72f2ed9](https://github.com/flightstrips/FlightStrips/commit/72f2ed93f8e1a7edf92cbf91c5c49268293e9a3b))
* **aman:** retain feasible timing after insertion with basic estimates ([#1486](https://github.com/flightstrips/FlightStrips/issues/1486)) ([a41df28](https://github.com/flightstrips/FlightStrips/commit/a41df2827bd912445b436e4c7c8a40de0d1affab)), refs [#1474](https://github.com/flightstrips/FlightStrips/issues/1474)
* **aman:** show landing gain and loss during EuroScope holds ([#1475](https://github.com/flightstrips/FlightStrips/issues/1475)) ([2dd2004](https://github.com/flightstrips/FlightStrips/commit/2dd200496e5e66f74557977e1a3d2387fcc5549d))

## [3.19.2](https://github.com/flightstrips/FlightStrips/compare/backend/v3.19.1...backend/v3.19.2) (2026-12-18)


### Bug Fixes

* **aman:** publish EAT at the feeder fix ([#1406](https://github.com/flightstrips/FlightStrips/issues/1406)) ([ecd9dee](https://github.com/flightstrips/FlightStrips/commit/ecd9dee928e18063791d1c2c98ad6715c819bf6a))
* **clearance:** write the EKYT first route waypoint in the SID box when CLD is pressed ([#1427](https://github.com/flightstrips/FlightStrips/issues/1427)) ([88ce6f8](https://github.com/flightstrips/FlightStrips/commit/88ce6f84cd83dbe9e7316d7307606f3c77b462e7))
* **clearance:** write the RADIS initial flight level only once the clearance is given ([#1422](https://github.com/flightstrips/FlightStrips/issues/1422)) ([8e66de8](https://github.com/flightstrips/FlightStrips/commit/8e66de8fdf3d32c2d14056088b63303e073a1c8f))
* **stand:** allow Code F aircraft on the EKCH cargo stands ([#1440](https://github.com/flightstrips/FlightStrips/issues/1440)) ([15840e5](https://github.com/flightstrips/FlightStrips/commit/15840e5d4a9b71486d0e59c1ee313ba54a2fbdf2))
* **stand:** recognize ADZ flights as cargo ([#1435](https://github.com/flightstrips/FlightStrips/issues/1435)) ([5d3ea36](https://github.com/flightstrips/FlightStrips/commit/5d3ea3667ee6dbf0a11cecfe1c9838cb649687cb))
* **strip:** stop RADIS runway moves writing LAND into the EuroScope tag ([#1436](https://github.com/flightstrips/FlightStrips/issues/1436)) ([312cbe0](https://github.com/flightstrips/FlightStrips/commit/312cbe065bc6816d139c17da23451c55384342e5))

## [3.19.1](https://github.com/flightstrips/FlightStrips/compare/backend/v3.19.0...backend/v3.19.1) (2026-12-17)


### Bug Fixes

* **aman:** allow holding lookups before the first session state ([#1416](https://github.com/flightstrips/FlightStrips/issues/1416)) ([267c660](https://github.com/flightstrips/FlightStrips/commit/267c660d306ef17b1943d90d48c1a6fd955eb9d6))
* **session:** keep AMAN failures from blocking controller login ([#1417](https://github.com/flightstrips/FlightStrips/issues/1417)) ([329a07f](https://github.com/flightstrips/FlightStrips/commit/329a07f09feaed3d3d42aa6c5503b8d35d4a27b4))

## [3.19.0](https://github.com/flightstrips/FlightStrips/compare/backend/v3.18.0...backend/v3.19.0) (2026-12-17)


### Features

* **airport:** enable EKBI and EKYT alongside EKCH ([#1404](https://github.com/flightstrips/FlightStrips/issues/1404)) ([cdef2e6](https://github.com/flightstrips/FlightStrips/commit/cdef2e6f1206ad4f5b1c7643e4c7dbb85de8488b))
* **strip:** assign departure squawks automatically at RADIS airports ([#1398](https://github.com/flightstrips/FlightStrips/issues/1398)) ([8b3ffda](https://github.com/flightstrips/FlightStrips/commit/8b3ffda65fe176d88f1b3cd50627b483b64b342d))
* **strip:** split the RADIS ACTIVE bay into top-down and bottom-up sections ([#1400](https://github.com/flightstrips/FlightStrips/issues/1400)) ([64e6f0f](https://github.com/flightstrips/FlightStrips/commit/64e6f0f75a664274e1a5f33c231b7314afc8d8aa)), refs [#1394](https://github.com/flightstrips/FlightStrips/issues/1394)


### Bug Fixes

* **playback:** synchronize radar tag clearances with EuroScope assignments ([#1386](https://github.com/flightstrips/FlightStrips/issues/1386)) ([ec90282](https://github.com/flightstrips/FlightStrips/commit/ec902823bb881e72f161443830c6e5f451a47e56))

## [3.18.0](https://github.com/flightstrips/FlightStrips/compare/backend/v3.17.0...backend/v3.18.0) (2026-12-15)


### Features

* **playback:** approved reviewer access to other controllers' sessions ([#1375](https://github.com/flightstrips/FlightStrips/issues/1375)) ([dfb39f9](https://github.com/flightstrips/FlightStrips/commit/dfb39f9cda2f5957352da0b379ca872528c4f245))
* **playback:** follow a recording live while it is being captured ([#1376](https://github.com/flightstrips/FlightStrips/issues/1376)) ([71f8fb5](https://github.com/flightstrips/FlightStrips/commit/71f8fb5d07cd83fd8518dd4f2437414be7c2ad3f))
* **playback:** measure recording performance and usage in Grafana ([#1374](https://github.com/flightstrips/FlightStrips/issues/1374)) ([f65a065](https://github.com/flightstrips/FlightStrips/commit/f65a065016c45425fbefa5d8b38dfbd0033814f0))

## [3.17.0](https://github.com/flightstrips/FlightStrips/compare/backend/v3.16.0...backend/v3.17.0) (2026-12-15)


### Features

* **recordings:** archive controller sessions automatically ([#1366](https://github.com/flightstrips/FlightStrips/issues/1366)) ([3e37b7c](https://github.com/flightstrips/FlightStrips/commit/3e37b7c04d8f91670547bb3fcf9908a4dfddea95))

## [3.16.0](https://github.com/flightstrips/FlightStrips/compare/backend/v3.15.0...backend/v3.16.0) (2026-12-14)


### Features

* **cdm:** exchange regional departure milestones and CTOTs with vIFF ([#1301](https://github.com/flightstrips/FlightStrips/issues/1301)) ([19b1fc5](https://github.com/flightstrips/FlightStrips/commit/19b1fc554fa7fcc4fa8666be87768d958c9accdc)), refs [#1340](https://github.com/flightstrips/FlightStrips/issues/1340)
* **clearance:** select RADIS headings and departure points ([#1288](https://github.com/flightstrips/FlightStrips/issues/1288)) ([18c97bf](https://github.com/flightstrips/FlightStrips/commit/18c97bff681c8e4e81a15101b9ec2247ed3ce1c3)), refs [#1336](https://github.com/flightstrips/FlightStrips/issues/1336)
* **clearance:** synchronize RADIS departure clearances with EuroScope ([#1358](https://github.com/flightstrips/FlightStrips/issues/1358)) ([7e9b9d8](https://github.com/flightstrips/FlightStrips/commit/7e9b9d8a462d0fb01b75b93f7622cd43dcf5949f)), refs [#1338](https://github.com/flightstrips/FlightStrips/issues/1338)
* **strip:** manage regional flights from RADIS bay headings ([#1356](https://github.com/flightstrips/FlightStrips/issues/1356)) ([e282f39](https://github.com/flightstrips/FlightStrips/commit/e282f3993250e1120e7754d82b5e28e1fa9d4972))
* **strip:** mark RADIS runway occupancy on request ([#1359](https://github.com/flightstrips/FlightStrips/issues/1359)) ([87716ce](https://github.com/flightstrips/FlightStrips/commit/87716ce4924ef1aa75910695ee64e7f6fc82aa8d)), refs [#1339](https://github.com/flightstrips/FlightStrips/issues/1339)
* **strip:** offer runway and taxi maps on regional RADIS strips ([#1352](https://github.com/flightstrips/FlightStrips/issues/1352)) ([cab7841](https://github.com/flightstrips/FlightStrips/commit/cab784176c9df4a8cdb0ac495d602207a32bbe70))
* **strip:** order RADIS arrivals above departures in the passive bay ([#1289](https://github.com/flightstrips/FlightStrips/issues/1289)) ([f01eccb](https://github.com/flightstrips/FlightStrips/commit/f01eccb1e06d9684fe1c0070a41421f5c5b2bf92))
* **strip:** prefill RADIS endurance and persons on board ([#1357](https://github.com/flightstrips/FlightStrips/issues/1357)) ([197b2b0](https://github.com/flightstrips/FlightStrips/commit/197b2b0ec5f0f958934c849c602b9a3e3b4ee4f1)), refs [#1337](https://github.com/flightstrips/FlightStrips/issues/1337)
* **strip:** show RADIS arrival plans and choose arrival points and approaches ([#1300](https://github.com/flightstrips/FlightStrips/issues/1300)) ([0995877](https://github.com/flightstrips/FlightStrips/commit/0995877977de69f868ad3336e97894be041733a7)), refs [#1341](https://github.com/flightstrips/FlightStrips/issues/1341)


### Bug Fixes

* **aman:** apply rate reductions after the last committed approach ([#1325](https://github.com/flightstrips/FlightStrips/issues/1325)) ([b06f834](https://github.com/flightstrips/FlightStrips/commit/b06f83430158643a97a9ffb1dfda44bfd138df9b)), refs [#1316](https://github.com/flightstrips/FlightStrips/issues/1316)
* **aman:** keep automatic releases available after a rate reduction ([#1348](https://github.com/flightstrips/FlightStrips/issues/1348)) ([d29cc23](https://github.com/flightstrips/FlightStrips/commit/d29cc237623688372ab5a84486688fd84f5d82ed)), refs [#1345](https://github.com/flightstrips/FlightStrips/issues/1345)
* **aman:** limit holding order to aircraft on the holding list ([#1326](https://github.com/flightstrips/FlightStrips/issues/1326)) ([e14df6b](https://github.com/flightstrips/FlightStrips/commit/e14df6b8da9f59ecdd8030ad72d3d8e1675b419e))
* **aman:** stabilize holding releases across FMP sequence changes ([#1324](https://github.com/flightstrips/FlightStrips/issues/1324)) ([398b924](https://github.com/flightstrips/FlightStrips/commit/398b924286b3898b648f6501c891c704c922e20d))
* **clearance:** check conflicts by physical runway ([#1311](https://github.com/flightstrips/FlightStrips/issues/1311)) ([f42143c](https://github.com/flightstrips/FlightStrips/commit/f42143c92cc2bc3838f5b8e3209558293767cadb))
* **strip:** limit automatic RADIS departure times to departures ([#1351](https://github.com/flightstrips/FlightStrips/issues/1351)) ([c6070e7](https://github.com/flightstrips/FlightStrips/commit/c6070e75bcf415b4008c9b5921f1005aa16aeba6))
* **strip:** prevent stale EuroScope handoffs from blocking acceptance ([#1310](https://github.com/flightstrips/FlightStrips/issues/1310)) ([52f78c9](https://github.com/flightstrips/FlightStrips/commit/52f78c9ca72b81b4285114f46b20df4406eecbc1))
* **strip:** reconsider regional arrivals as they enter RADIS range ([#1353](https://github.com/flightstrips/FlightStrips/issues/1353)) ([13c6b52](https://github.com/flightstrips/FlightStrips/commit/13c6b5271c6757b5b5b7b58c0493dcf3b938ae8c))

## [3.15.0](https://github.com/flightstrips/FlightStrips/compare/backend/v3.14.0...backend/v3.15.0) (2026-12-13)


### Features

* **aman:** send holding EAT to a controller callsign ([#1277](https://github.com/flightstrips/FlightStrips/issues/1277)) ([8b28594](https://github.com/flightstrips/FlightStrips/commit/8b28594d9ab3c1502a3dd549af93ed34cb8e5c14))
* **strip:** hide uncoordinated startup strips from apron while SEQ PLN is online ([#1271](https://github.com/flightstrips/FlightStrips/issues/1271)) ([2b44836](https://github.com/flightstrips/FlightStrips/commit/2b4483646671495a954e8bb243c980b5c2d47fe5))


### Bug Fixes

* **aman:** batch changed stand ETA projections ([#1280](https://github.com/flightstrips/FlightStrips/issues/1280)) ([18026ed](https://github.com/flightstrips/FlightStrips/commit/18026eda84c6ca9f1efbb0f5978e27eb1c1857ad))
* **aman:** deliver EuroScope guidance without granting EKCH master eligibility ([#1296](https://github.com/flightstrips/FlightStrips/issues/1296)) ([5469a41](https://github.com/flightstrips/FlightStrips/commit/5469a415710361b075ab2a2066da7f5d99f6ed2d))
* **aman:** give established holds priority over conflicting arrivals ([#1293](https://github.com/flightstrips/FlightStrips/issues/1293)) ([a0b8b31](https://github.com/flightstrips/FlightStrips/commit/a0b8b31ed72c93088a2e19c9c59e0ed2b3eaac38))
* **aman:** improve climbing aircraft estimates and STAR interleaving ([#1292](https://github.com/flightstrips/FlightStrips/issues/1292)) ([9c4b83e](https://github.com/flightstrips/FlightStrips/commit/9c4b83e4c6064625cba757d74824440ac0ba7498))
* **aman:** recover reachable runway gaps after manual changes ([#1294](https://github.com/flightstrips/FlightStrips/issues/1294)) ([c43b689](https://github.com/flightstrips/FlightStrips/commit/c43b689a885a7843b6ee6c387cb86b9c3a6c5776))
* **aman:** recover saved controller updates and replan reduced arrival rates ([#1297](https://github.com/flightstrips/FlightStrips/issues/1297)) ([31d494d](https://github.com/flightstrips/FlightStrips/commit/31d494dd067164063aaf8618bd198a72c69bdf87))
* **aman:** retain committed targets and publish spacing conflicts ([#1291](https://github.com/flightstrips/FlightStrips/issues/1291)) ([27de330](https://github.com/flightstrips/FlightStrips/commit/27de33032ff40f4689788476fea4d7088e44f272))
* **aman:** run stand ETA projection off the command path ([#1279](https://github.com/flightstrips/FlightStrips/issues/1279)) ([e2449f6](https://github.com/flightstrips/FlightStrips/commit/e2449f6b2f505f2537f9a1b72af67f758d5fc434))
* **aman:** settle EKCH holding order before approach reservations ([#1290](https://github.com/flightstrips/FlightStrips/issues/1290)) ([e1bc8ec](https://github.com/flightstrips/FlightStrips/commit/e1bc8ecfe9ffbdeb9492d6ce26268d9643b8706d))
* **strip:** correct EKCH handoff routing ([#1299](https://github.com/flightstrips/FlightStrips/issues/1299)) ([c373773](https://github.com/flightstrips/FlightStrips/commit/c373773972d7ba79b206d753c2da2bddcc2a4e6a))
* **strip:** keep apron-routed strips coloured on apron layouts ([#1274](https://github.com/flightstrips/FlightStrips/issues/1274)) ([8dc6493](https://github.com/flightstrips/FlightStrips/commit/8dc649343b4732f41897e3d2e5238fe9e1cdcfa7))
* **websocket:** keep EuroScope heartbeats responsive under load ([#1287](https://github.com/flightstrips/FlightStrips/issues/1287)) ([84c99bc](https://github.com/flightstrips/FlightStrips/commit/84c99bc15c1fe042100be44878766c9ee311619b))

## [3.14.0](https://github.com/flightstrips/FlightStrips/compare/backend/v3.13.0...backend/v3.14.0) (2026-12-09)


### Features

* **strip:** align RADIS board and dialogs with Figma ([#1175](https://github.com/flightstrips/FlightStrips/issues/1175)) ([6dd378f](https://github.com/flightstrips/FlightStrips/commit/6dd378f0de2289f749435e4b8b9f98f34f87bd3e))
* **strip:** apply confirmed regional RADIS rules and sector definitions ([#1100](https://github.com/flightstrips/FlightStrips/issues/1100)) ([efaf5f4](https://github.com/flightstrips/FlightStrips/commit/efaf5f487f9a0d25eb2d35b876c1f917e785c6b2))


### Bug Fixes

* **session:** coalesce weather refreshes and verify airport isolation ([#1091](https://github.com/flightstrips/FlightStrips/issues/1091)) ([0fb5e06](https://github.com/flightstrips/FlightStrips/commit/0fb5e06958691e1bc5399527564af85de768733d))
* **session:** configure regional airport eligibility and sector hints ([#1095](https://github.com/flightstrips/FlightStrips/issues/1095)) ([a066010](https://github.com/flightstrips/FlightStrips/commit/a066010161938f6b8d1e78ad92de201fd43ffa0f))

## [3.13.0](https://github.com/flightstrips/FlightStrips/compare/backend/v3.12.2...backend/v3.13.0) (2026-12-07)


### Features

* **aman:** resequence holding stacks after altitude changes ([#1255](https://github.com/flightstrips/FlightStrips/issues/1255)) ([650744f](https://github.com/flightstrips/FlightStrips/commit/650744f791dd36b7f1792c918beaec879ffc7272))


### Bug Fixes

* **aman:** preserve committed terminal arrival targets ([#1254](https://github.com/flightstrips/FlightStrips/issues/1254)) ([b1b99e3](https://github.com/flightstrips/FlightStrips/commit/b1b99e3c713feb41375ddc975d0c8389eccdea09))
* **aman:** recover dependent vacancy promotions ([#1253](https://github.com/flightstrips/FlightStrips/issues/1253)) ([1879a5b](https://github.com/flightstrips/FlightStrips/commit/1879a5b4e48319f5718e6f0622fd900733bf130a))
* **aman:** resolve TESPT arrivals and keep TMA promotion active ([#1244](https://github.com/flightstrips/FlightStrips/issues/1244)) ([5f62703](https://github.com/flightstrips/FlightStrips/commit/5f62703ee36439a9fa0e6d1202fc77b2aa85ee79))
* **aman:** show current projected routes in flight information ([#1256](https://github.com/flightstrips/FlightStrips/issues/1256)) ([3de6611](https://github.com/flightstrips/FlightStrips/commit/3de6611829805db4d0315333c3b6765522e7a499))

## [3.12.2](https://github.com/flightstrips/FlightStrips/compare/backend/v3.12.1...backend/v3.12.2) (2026-11-30)


### Bug Fixes

* **aman:** update EKCH to AIRAC 2612 ([#1242](https://github.com/flightstrips/FlightStrips/issues/1242)) ([7cbda29](https://github.com/flightstrips/FlightStrips/commit/7cbda296fbbb80fcdf1315bf2ded04c4408ffaf0))

## [3.12.1](https://github.com/flightstrips/FlightStrips/compare/backend/v3.12.0...backend/v3.12.1) (2026-11-30)


### Bug Fixes

* **aman:** correct stable arrival order across intervening traffic ([#1237](https://github.com/flightstrips/FlightStrips/issues/1237)) ([032d0d0](https://github.com/flightstrips/FlightStrips/commit/032d0d0cc2ae229df96ae805bd8fd92def128f7d))
* **stand:** prefer stands A30–A34 for VIP flights ([#1238](https://github.com/flightstrips/FlightStrips/issues/1238)) ([c2ccd09](https://github.com/flightstrips/FlightStrips/commit/c2ccd094a281b045b3900d9978540f4931a9baeb))

## [3.12.0](https://github.com/flightstrips/FlightStrips/compare/backend/v3.11.1...backend/v3.12.0) (2026-11-29)


### Features

* **aman:** add FORCE FMP and let controllers sequence their STAR families ([#1210](https://github.com/flightstrips/FlightStrips/issues/1210)) ([ecc67cb](https://github.com/flightstrips/FlightStrips/commit/ecc67cbaed38378dd6a2d2abac2b06dba16ee4d8))
* **stand:** serve every GSX profile the same stand and pushback data ([3dd185a](https://github.com/flightstrips/FlightStrips/commit/3dd185a9c15f52f52ccb6ea3d9d83419871975a4))

## [3.11.1](https://github.com/flightstrips/FlightStrips/compare/backend/v3.11.0...backend/v3.11.1) (2026-11-24)


### Bug Fixes

* **clearance:** correct text climb and pushback QNH ([#1225](https://github.com/flightstrips/FlightStrips/issues/1225)) ([79387f4](https://github.com/flightstrips/FlightStrips/commit/79387f4eec2b3277de561348e738170f1a598a52))
* **strip:** allow assumption of locked unowned strips ([#1224](https://github.com/flightstrips/FlightStrips/issues/1224)) ([14b95df](https://github.com/flightstrips/FlightStrips/commit/14b95dfd25a95cf3dc49a806ff4b10c3f7c9bdd6))

## [3.11.0](https://github.com/flightstrips/FlightStrips/compare/backend/v3.10.0...backend/v3.11.0) (2026-11-24)


### Features

* **stand:** match pushback routes by position so any GSX profile works ([#1205](https://github.com/flightstrips/FlightStrips/issues/1205)) ([d759259](https://github.com/flightstrips/FlightStrips/commit/d759259efb47c08269ea255dda83d54117a10178))

## [3.10.0](https://github.com/flightstrips/FlightStrips/compare/backend/v3.9.2...backend/v3.10.0) (2026-11-22)


### Features

* **aman:** refine timeline scrolling, flight menus and cleared flight levels ([#1198](https://github.com/flightstrips/FlightStrips/issues/1198)) ([2de7ef4](https://github.com/flightstrips/FlightStrips/commit/2de7ef46b6e753630a592a5d3e5dcdb1f7b7e730))


### Bug Fixes

* **aman:** give stand assignments an arrival ETA and keep estimated stands stable ([#1200](https://github.com/flightstrips/FlightStrips/issues/1200)) ([daf6639](https://github.com/flightstrips/FlightStrips/commit/daf66397398f1947bf2d584097836cc1ece2d872))
* **stand:** release departure stands once their aircraft is no longer seen ([#1206](https://github.com/flightstrips/FlightStrips/issues/1206)) ([4929e0c](https://github.com/flightstrips/FlightStrips/commit/4929e0cfe720f689df1c70cd00203444c88e1fb5))

## [3.9.2](https://github.com/flightstrips/FlightStrips/compare/backend/v3.9.1...backend/v3.9.2) (2026-11-19)


### Bug Fixes

* **aman:** explain why aircraft swaps are unavailable ([#1178](https://github.com/flightstrips/FlightStrips/issues/1178)) ([320ce2c](https://github.com/flightstrips/FlightStrips/commit/320ce2c98544feea6abf802dbb9cfdaf910134e8))
* **aman:** keep holding cleared altitudes synchronized ([#1184](https://github.com/flightstrips/FlightStrips/issues/1184)) ([e69ed35](https://github.com/flightstrips/FlightStrips/commit/e69ed35c02befed3daf65fba4a613f22d416bb8d))
* **aman:** preserve TMA promotion during ETA smoothing ([#1179](https://github.com/flightstrips/FlightStrips/issues/1179)) ([22e64cf](https://github.com/flightstrips/FlightStrips/commit/22e64cf789e2d10126086bc08d2a387267970395))
* **aman:** recover landed flights after reconnect ([#1180](https://github.com/flightstrips/FlightStrips/issues/1180)) ([8cba945](https://github.com/flightstrips/FlightStrips/commit/8cba94570af05db179d4e524c152600e6aa25328))
* **aman:** reduce route-fact queries and sequencing latency ([#1188](https://github.com/flightstrips/FlightStrips/issues/1188)) ([4a945ec](https://github.com/flightstrips/FlightStrips/commit/4a945ec3b874e6633764817a1349bae235e42ebb))
* **aman:** require airborne evidence and preserve STAR interleaving ([#1181](https://github.com/flightstrips/FlightStrips/issues/1181)) ([3474b73](https://github.com/flightstrips/FlightStrips/commit/3474b73e3dc2c5f340c189e77de15d47ffce57a9))
* **strip:** recheck departure observations after reassignment ([#1193](https://github.com/flightstrips/FlightStrips/issues/1193)) ([6059242](https://github.com/flightstrips/FlightStrips/commit/60592423cf25101aaf46c810dd81ca47a39674d9))
* **strip:** recover rejected actions without resetting the board ([#1186](https://github.com/flightstrips/FlightStrips/issues/1186)) ([9a260bf](https://github.com/flightstrips/FlightStrips/commit/9a260bfe4aeac696693d22d379b90f21aa9ca08d))
* **strip:** release stale departure stand blocks ([#1190](https://github.com/flightstrips/FlightStrips/issues/1190)) ([087db06](https://github.com/flightstrips/FlightStrips/commit/087db06892b21e869926e627612b89b8e0862b12))
* **websocket:** classify connection rejections and log user CID ([#1182](https://github.com/flightstrips/FlightStrips/issues/1182)) ([834edf5](https://github.com/flightstrips/FlightStrips/commit/834edf5ea39488923eb03d25f2d0d807a759717e))
* **websocket:** recover stalled connections and preserve board state ([#1189](https://github.com/flightstrips/FlightStrips/issues/1189)) ([2148642](https://github.com/flightstrips/FlightStrips/commit/2148642a8790219fd2e3ee399512fbf7e0db4f11))
* **websocket:** reduce position processing contention ([#1185](https://github.com/flightstrips/FlightStrips/issues/1185)) ([9b76e8f](https://github.com/flightstrips/FlightStrips/commit/9b76e8f2c2c50037400b843309ff8c89de85054f))

## [3.9.1](https://github.com/flightstrips/FlightStrips/compare/backend/v3.9.0...backend/v3.9.1) (2026-11-15)


### Bug Fixes

* **vacs:** relay browser controls through the selected plugin ([#1168](https://github.com/flightstrips/FlightStrips/issues/1168)) ([efad871](https://github.com/flightstrips/FlightStrips/commit/efad8711f8904e473267c572f82bb5f8001a9d96))

## [3.9.0](https://github.com/flightstrips/FlightStrips/compare/backend/v3.8.3...backend/v3.9.0) (2026-11-15)


### Features

* add map restrictions and message acknowledgements ([#1102](https://github.com/flightstrips/FlightStrips/issues/1102)) ([a0b5e71](https://github.com/flightstrips/FlightStrips/commit/a0b5e71e26bff0374c79b46bb0cab9891630252c))
* **aman:** add resilient estimates and STAR-aware insertion ([#1151](https://github.com/flightstrips/FlightStrips/issues/1151)) ([b53eb1b](https://github.com/flightstrips/FlightStrips/commit/b53eb1b89d1b883d4f613161b036562cfe4cbdea))
* **aman:** add sector-file navigation fallback ([#1146](https://github.com/flightstrips/FlightStrips/issues/1146)) ([cc173f8](https://github.com/flightstrips/FlightStrips/commit/cc173f8f13a437cc97f15db38df8e81ac49e9d16))
* **aman:** synchronize aircraft selection from EuroScope ([#1141](https://github.com/flightstrips/FlightStrips/issues/1141)) ([128322a](https://github.com/flightstrips/FlightStrips/commit/128322aa2e91bf6c62784bf78bedaf72c1109b50))
* **ekch:** expire stand arrivals and add apron crossing controls ([#1129](https://github.com/flightstrips/FlightStrips/issues/1129)) ([357a61a](https://github.com/flightstrips/FlightStrips/commit/357a61af449611ac27a1a0705b71f1a2e9bda487))
* **stand:** block unavailable arrival stands ([#1132](https://github.com/flightstrips/FlightStrips/issues/1132)) ([71cb07a](https://github.com/flightstrips/FlightStrips/commit/71cb07ad1e6f66ee640b573fa99877c5da9b29f2))


### Bug Fixes

* **aman:** exclude planned approach absorption from gain-loss guidance ([#1161](https://github.com/flightstrips/FlightStrips/issues/1161)) ([bbe9c34](https://github.com/flightstrips/FlightStrips/commit/bbe9c34e0cff749f3cf3d105c45d275d88b179e8))
* **aman:** keep timing advisories from blocking approach intake ([#1158](https://github.com/flightstrips/FlightStrips/issues/1158)) ([84281a5](https://github.com/flightstrips/FlightStrips/commit/84281a50a253e99f80eb75419b8e5da4ab6015ac))
* **aman:** preserve same-STAR order and allow superstable swaps ([#1153](https://github.com/flightstrips/FlightStrips/issues/1153)) ([c878f98](https://github.com/flightstrips/FlightStrips/commit/c878f9827f041d03cc0c3e1b34e234fcdb0acb83))
* **aman:** retain verified sector route suffixes ([#1155](https://github.com/flightstrips/FlightStrips/issues/1155)) ([c6df8bd](https://github.com/flightstrips/FlightStrips/commit/c6df8bdd54a7a439a0552359f3d125d4cc3539f4))
* **aman:** show holding release guidance from EAT minus four minutes ([#1137](https://github.com/flightstrips/FlightStrips/issues/1137)) ([a4a960e](https://github.com/flightstrips/FlightStrips/commit/a4a960e200496f3bab5a7938c4a7bd07495b301b))
* **aman:** stabilize early TMA release forecasts ([#1163](https://github.com/flightstrips/FlightStrips/issues/1163)) ([e761afc](https://github.com/flightstrips/FlightStrips/commit/e761afcac89eeae2fe25fddfa60a31c5f5dc4236))
* **session:** preserve observations across airport memberships ([#1144](https://github.com/flightstrips/FlightStrips/issues/1144)) ([310e6e1](https://github.com/flightstrips/FlightStrips/commit/310e6e16329e9a115e7f5ec34b9d95c3cdb43f79))
* **session:** recover stalled startup and reconnects ([#1162](https://github.com/flightstrips/FlightStrips/issues/1162)) ([a502230](https://github.com/flightstrips/FlightStrips/commit/a5022304a225feb95159ca9d6d8d9b4ccba296d4))
* **session:** synchronize replay frequency updates with master elections ([#1147](https://github.com/flightstrips/FlightStrips/issues/1147)) ([da4cd4f](https://github.com/flightstrips/FlightStrips/commit/da4cd4fefab71c687e64c25ebd782fa9ae30f16d))
* **strip:** correct EKCH arrival and departure transfers ([#1131](https://github.com/flightstrips/FlightStrips/issues/1131)) ([707da08](https://github.com/flightstrips/FlightStrips/commit/707da08126c8ac3700f85f6ced5a5f6c0dc2c9af))

## [3.8.3](https://github.com/flightstrips/FlightStrips/compare/backend/v3.8.2...backend/v3.8.3) (2026-11-10)


### Bug Fixes

* **aman:** fill vacant arrival slots across STAR streams ([#1124](https://github.com/flightstrips/FlightStrips/issues/1124)) ([16e08bd](https://github.com/flightstrips/FlightStrips/commit/16e08bd96ee509ea0230b7f121219680062dcb06))
* **aman:** preserve EAT publication after holding queue repair ([#1123](https://github.com/flightstrips/FlightStrips/issues/1123)) ([7150049](https://github.com/flightstrips/FlightStrips/commit/715004915929270c3d2496adcc6122fe0f2e79d9))
* **aman:** preserve holding priority across arrival streams ([#1135](https://github.com/flightstrips/FlightStrips/issues/1135)) ([3e75290](https://github.com/flightstrips/FlightStrips/commit/3e752905125838fb71007455f2e8d6789e10ba9a))
* **aman:** preserve local order while optimizing arrival slots ([#1136](https://github.com/flightstrips/FlightStrips/issues/1136)) ([f669cdb](https://github.com/flightstrips/FlightStrips/commit/f669cdb2dbf8e69d0e1dcde675236bc766232ca7))
* **aman:** prioritize holding traffic when filling arrival gaps ([#1127](https://github.com/flightstrips/FlightStrips/issues/1127)) ([7a40b76](https://github.com/flightstrips/FlightStrips/commit/7a40b763e20db9ad1f0996799adfe828f8fca90b))
* **aman:** rebuild arrival sequences from scratch ([#1121](https://github.com/flightstrips/FlightStrips/issues/1121)) ([97cc35f](https://github.com/flightstrips/FlightStrips/commit/97cc35fccb98600cc220dd25e044d28b59b319f2))
* **aman:** restore network arrivals after EuroScope withdrawal ([#1122](https://github.com/flightstrips/FlightStrips/issues/1122)) ([f8f65a3](https://github.com/flightstrips/FlightStrips/commit/f8f65a3136bc418bf37fdd1388f016879f55540d))
* **aman:** support EuroScope STAR entry reassignment ([#1115](https://github.com/flightstrips/FlightStrips/issues/1115)) ([8f6583e](https://github.com/flightstrips/FlightStrips/commit/8f6583ea6d27211dca0cbfcdf25941b877d985ba))
* **cdm:** preserve assigned TSAT when TOBT expires ([#1126](https://github.com/flightstrips/FlightStrips/issues/1126)) ([4b87d6a](https://github.com/flightstrips/FlightStrips/commit/4b87d6a64e2d1229a06def2357da43910e17fe30))

## [3.8.2](https://github.com/flightstrips/FlightStrips/compare/backend/v3.8.1...backend/v3.8.2) (2026-11-09)


### Bug Fixes

* **aman:** resolve downstream and qualified arrival joins ([#1117](https://github.com/flightstrips/FlightStrips/issues/1117)) ([b81dc11](https://github.com/flightstrips/FlightStrips/commit/b81dc11786e6522d98acd34d0ef98c580da5ce14))

## [3.8.1](https://github.com/flightstrips/FlightStrips/compare/backend/v3.8.0...backend/v3.8.1) (2026-11-09)


### Bug Fixes

* **aman:** use vIFF routes without filed waypoint matching ([#1114](https://github.com/flightstrips/FlightStrips/issues/1114)) ([ab08ee5](https://github.com/flightstrips/FlightStrips/commit/ab08ee584d6de0067ed855646976398b658ab810))

## [3.8.0](https://github.com/flightstrips/FlightStrips/compare/backend/v3.7.0...backend/v3.8.0) (2026-11-08)


### Features

* **aman:** resolve routes from shared vIFF arrivals ([#1105](https://github.com/flightstrips/FlightStrips/issues/1105)) ([832d20e](https://github.com/flightstrips/FlightStrips/commit/832d20ef6ca8bc812ebd130e8967772347788784))


### Bug Fixes

* **stand:** refine departure release and EST display ([#1104](https://github.com/flightstrips/FlightStrips/issues/1104)) ([19e0ff9](https://github.com/flightstrips/FlightStrips/commit/19e0ff988ac21031f943bfa207af0edcaba20805))

## [3.7.0](https://github.com/flightstrips/FlightStrips/compare/backend/v3.6.0...backend/v3.7.0) (2026-11-06)


### Features

* **cdm:** bind airport inputs and isolate session calculations ([#1061](https://github.com/flightstrips/FlightStrips/issues/1061)) ([626f2a1](https://github.com/flightstrips/FlightStrips/commit/626f2a1bc9852861896dc8047833c031429bfdfa))
* **clearance:** bind text pilot inputs and share backend weather ([#1067](https://github.com/flightstrips/FlightStrips/issues/1067)) ([b5617d5](https://github.com/flightstrips/FlightStrips/commit/b5617d5c8ab7d9bb347e8157515cc3d7277c4154))
* improve pilot EFB clearance and timing workflows ([#1058](https://github.com/flightstrips/FlightStrips/issues/1058)) ([f474c9f](https://github.com/flightstrips/FlightStrips/commit/f474c9f2478ec29deff5e650b5a955f19171d8e9))
* **session:** add typed plugin membership protocol context ([#1046](https://github.com/flightstrips/FlightStrips/issues/1046)) ([1ddb39a](https://github.com/flightstrips/FlightStrips/commit/1ddb39a9b7ba115d44d3058938b30930a3ac3c07))
* **session:** apply membership deltas with bounded takeover ([#1074](https://github.com/flightstrips/FlightStrips/issues/1074)) ([d943f4f](https://github.com/flightstrips/FlightStrips/commit/d943f4fded53705e6b169352d5c5b8c8d5c2bfd6))
* **session:** assemble EKCH from its combined definition ([#1026](https://github.com/flightstrips/FlightStrips/issues/1026)) ([cd773af](https://github.com/flightstrips/FlightStrips/commit/cd773af4ea8bcccf3bea4b3323d9972177f1b62b))
* **session:** decode strict combined airport definitions ([#1023](https://github.com/flightstrips/FlightStrips/issues/1023)) ([876fc66](https://github.com/flightstrips/FlightStrips/commit/876fc66995d85819938dfdcf9a013ac363514563))
* **session:** define typed workflow decisions and handler actions ([#1038](https://github.com/flightstrips/FlightStrips/issues/1038)) ([f51f9ab](https://github.com/flightstrips/FlightStrips/commit/f51f9aba7dd05e4deacbe5a1cfa95d91ebdb4b66))
* **session:** discover authorized boards and own instances ([#1060](https://github.com/flightstrips/FlightStrips/issues/1060)) ([f536f19](https://github.com/flightstrips/FlightStrips/commit/f536f19b9bcff020717b09678126d127bb2492f3))
* **session:** elect and fence masters independently per membership ([#1052](https://github.com/flightstrips/FlightStrips/issues/1052)) ([d303af0](https://github.com/flightstrips/FlightStrips/commit/d303af0c8d4d5ab07f04c598a15d2b7ec8ff74d3))
* **session:** evaluate configured airport responsibilities and radio eligibility ([#1070](https://github.com/flightstrips/FlightStrips/issues/1070)) ([2a752ca](https://github.com/flightstrips/FlightStrips/commit/2a752cafa30e8dbf415cb29c36ebbf6756344365))
* **session:** multiplex plugin transport memberships ([#1047](https://github.com/flightstrips/FlightStrips/issues/1047)) ([386db7f](https://github.com/flightstrips/FlightStrips/commit/386db7fb288012d2167370566003dbc251416104))
* **session:** normalize shared staffing and radio evidence for coverage ([#1071](https://github.com/flightstrips/FlightStrips/issues/1071)) ([2795a69](https://github.com/flightstrips/FlightStrips/commit/2795a69caba224d9d10ea27697a4cec07ac39503))
* **session:** preserve coverage across stale and unknown evidence ([#1075](https://github.com/flightstrips/FlightStrips/issues/1075)) ([42d6baf](https://github.com/flightstrips/FlightStrips/commit/42d6baf70caa2cc5637ab959705d56aa03a9488c))
* **session:** register immutable typed airport definitions ([#1024](https://github.com/flightstrips/FlightStrips/issues/1024)) ([0cff083](https://github.com/flightstrips/FlightStrips/commit/0cff0835e7ceb5044bd89d11416b311e64fbcd61))
* **session:** rejoin airports automatically through retained control connections ([#1076](https://github.com/flightstrips/FlightStrips/issues/1076)) ([119fd91](https://github.com/flightstrips/FlightStrips/commit/119fd917001a44e934b7b280e07038f468906df8))
* **session:** resolve selected airport resources consistently ([#1025](https://github.com/flightstrips/FlightStrips/issues/1025)) ([7c45f90](https://github.com/flightstrips/FlightStrips/commit/7c45f907db3a89953ba3bb33a619960aa98b5f56))
* **session:** retain control presence and authorize membership discovery ([#1053](https://github.com/flightstrips/FlightStrips/issues/1053)) ([f52d1cd](https://github.com/flightstrips/FlightStrips/commit/f52d1cd63ce1fb83f2276bd4e82b2d3e0af4fa80))
* **session:** retain initiating authority through deferred workflow effects ([#1041](https://github.com/flightstrips/FlightStrips/issues/1041)) ([2b012ee](https://github.com/flightstrips/FlightStrips/commit/2b012ee35b636c765257ed1cfec07c17ac5d4663))
* **session:** share source refresh and retain live control demand ([#1059](https://github.com/flightstrips/FlightStrips/issues/1059)) ([104d3a6](https://github.com/flightstrips/FlightStrips/commit/104d3a6fbad42a4f0e3019efec4e61a8b1339592))
* **strip:** add local RADIS strips and connected-flight FIND ([#1086](https://github.com/flightstrips/FlightStrips/issues/1086)) ([fa325fa](https://github.com/flightstrips/FlightStrips/commit/fa325faebbf8cb883e94c0526fb7a0ac53cdd96e))
* **strip:** encode EKCH workflow and coordination decisions ([#1039](https://github.com/flightstrips/FlightStrips/issues/1039)) ([01deecf](https://github.com/flightstrips/FlightStrips/commit/01deecf57f20e4aea65243a1ecdbcea95caf593b))
* **strip:** execute bound workflows through existing strip paths ([#1040](https://github.com/flightstrips/FlightStrips/issues/1040)) ([47419bf](https://github.com/flightstrips/FlightStrips/commit/47419bfba9820b3db27bcc7d3450af7b678cd152))
* **strip:** integrate RADIS controls into the host board ([#1085](https://github.com/flightstrips/FlightStrips/issues/1085)) ([7e65cdf](https://github.com/flightstrips/FlightStrips/commit/7e65cdf06a1c19d2677aecafe4bfb893e799b4b3))
* **strip:** integrate RADIS services and validate airport sessions ([#1088](https://github.com/flightstrips/FlightStrips/issues/1088)) ([f0eca11](https://github.com/flightstrips/FlightStrips/commit/f0eca1155c39aff5497e794b9f8ac851ff075469))
* **strip:** persist shared RADIS boards through scoped workflows ([#1080](https://github.com/flightstrips/FlightStrips/issues/1080)) ([1e78e49](https://github.com/flightstrips/FlightStrips/commit/1e78e494652412767e9d153bce8cd0a2dfd1696c))
* **strip:** release tower tags on approach and centre ROF requests ([#967](https://github.com/flightstrips/FlightStrips/issues/967)) ([18c1d6b](https://github.com/flightstrips/FlightStrips/commit/18c1d6b0ccb7ab98126c54816ea7dec57be104eb))
* **strip:** retain RADIS removal state and restore airport strips ([#1087](https://github.com/flightstrips/FlightStrips/issues/1087)) ([6faebfd](https://github.com/flightstrips/FlightStrips/commit/6faebfd725c351c7884504ce5bebfb5115cd630b))
* **strip:** scope stand inputs and allocations to airport sessions ([#1065](https://github.com/flightstrips/FlightStrips/issues/1065)) ([4c9924e](https://github.com/flightstrips/FlightStrips/commit/4c9924ee21d44c77c217e9ed6088202789a41289))
* **strip:** verify production workflow isolation and extensibility ([#1042](https://github.com/flightstrips/FlightStrips/issues/1042)) ([8b6dfe7](https://github.com/flightstrips/FlightStrips/commit/8b6dfe7044d03d20ab05793f3becd315901e5570))
* **websocket:** authorize exact board subscriptions and action bindings ([#1066](https://github.com/flightstrips/FlightStrips/issues/1066)) ([9b36cb1](https://github.com/flightstrips/FlightStrips/commit/9b36cb1bbe12cb08dcacf202253e3bd86ac8a386))


### Bug Fixes

* **aman:** correct gap insertion and removal ([#1084](https://github.com/flightstrips/FlightStrips/issues/1084)) ([4a4189a](https://github.com/flightstrips/FlightStrips/commit/4a4189a4625ccbdf435a32b6064c26aaacac581e))
* **aman:** normalize signed zero in route checksums ([#1027](https://github.com/flightstrips/FlightStrips/issues/1027)) ([b0c1b5a](https://github.com/flightstrips/FlightStrips/commit/b0c1b5a213b95e298a99d954fd7e5ce3bb8ae632))
* **aman:** preserve forecasts across existing spacing conflicts ([#1031](https://github.com/flightstrips/FlightStrips/issues/1031)) ([ce8edb3](https://github.com/flightstrips/FlightStrips/commit/ce8edb347d0445698b395f166eef94e4a8417c7b))
* **aman:** recover arrival estimates from ambiguous route geometry ([#1035](https://github.com/flightstrips/FlightStrips/issues/1035)) ([caebc83](https://github.com/flightstrips/FlightStrips/commit/caebc83e63f6b9c13133f1b392f94349616e2ff6))
* **aman:** refresh holding clearances after cleared-level updates ([#1083](https://github.com/flightstrips/FlightStrips/issues/1083)) ([461c5d8](https://github.com/flightstrips/FlightStrips/commit/461c5d8ebb365095145ba90a0d0e385631e09d8e))
* **aman:** refresh STAR forecasts after runway changes ([#1034](https://github.com/flightstrips/FlightStrips/issues/1034)) ([4db9cef](https://github.com/flightstrips/FlightStrips/commit/4db9cef2a968ea7cc02bee4a391e1abdef9eaade))
* **pdc:** enforce airport capabilities across shared services ([#1068](https://github.com/flightstrips/FlightStrips/issues/1068)) ([3db7395](https://github.com/flightstrips/FlightStrips/commit/3db7395fad0fb63a1b74d7d2aae2d4751cbd1cfa))
* **session:** clean up scoped service work on expiry ([#1073](https://github.com/flightstrips/FlightStrips/issues/1073)) ([bf7fb37](https://github.com/flightstrips/FlightStrips/commit/bf7fb3743c6d2639ded5bfca26e90136ea7b2146))
* **session:** enforce production loader and schema parity ([#1029](https://github.com/flightstrips/FlightStrips/issues/1029)) ([66903be](https://github.com/flightstrips/FlightStrips/commit/66903bee0fe3a7f107d5d0e8e16c9e6b73e6b0b1))
* **session:** preserve new sessions during initial controller login ([#1036](https://github.com/flightstrips/FlightStrips/issues/1036)) ([f0fe329](https://github.com/flightstrips/FlightStrips/commit/f0fe3297e34ec81eff8a52441c1de58b07890fa3))
* **session:** retain scoped read-only boards and reject stale work ([#1069](https://github.com/flightstrips/FlightStrips/issues/1069)) ([edf513f](https://github.com/flightstrips/FlightStrips/commit/edf513f6e4140ba1b85d1a48c43d7513b5e0e0f0))

## [3.6.0](https://github.com/flightstrips/FlightStrips/compare/backend/v3.5.2...backend/v3.6.0) (2026-11-01)


### Features

* **aman:** add CTOT overview, non-compliance list and STAR overload warning ([#962](https://github.com/flightstrips/FlightStrips/issues/962)) ([3451c71](https://github.com/flightstrips/FlightStrips/commit/3451c7167979220e72ae81c3228bae20f3900eb5))
* **strip:** add APRON ARR messages and fix runway moves ([#963](https://github.com/flightstrips/FlightStrips/issues/963)) ([61042d3](https://github.com/flightstrips/FlightStrips/commit/61042d37156d4ee366d0f9d906d9e739d5811fcc))

## [3.5.2](https://github.com/flightstrips/FlightStrips/compare/backend/v3.5.1...backend/v3.5.2) (2026-10-29)


### Bug Fixes

* **aman:** update EKCH arrivals for AIRAC 2611 ([#955](https://github.com/flightstrips/FlightStrips/issues/955)) ([42290a3](https://github.com/flightstrips/FlightStrips/commit/42290a39e2e1d1734445bd471db06c8be476c00b))

## [3.5.1](https://github.com/flightstrips/FlightStrips/compare/backend/v3.5.0...backend/v3.5.1) (2026-10-27)


### Bug Fixes

* **aman:** isolate degraded aircraft and preserve arrival guidance ([#950](https://github.com/flightstrips/FlightStrips/issues/950)) ([b955150](https://github.com/flightstrips/FlightStrips/commit/b955150bd7599e4345d8b950215ddcb76a0f8398))
* **strip:** enforce reorder ownership with shared browser coverage ([#951](https://github.com/flightstrips/FlightStrips/issues/951)) ([2241ffb](https://github.com/flightstrips/FlightStrips/commit/2241ffb7f3fd68bfe62dc7305dcb70060a2814d0))

## [3.5.0](https://github.com/flightstrips/FlightStrips/compare/backend/v3.4.2...backend/v3.5.0) (2026-10-25)


### Features

* **aman:** allow swapping aircraft within a STAR sequence ([#936](https://github.com/flightstrips/FlightStrips/issues/936)) ([c391619](https://github.com/flightstrips/FlightStrips/commit/c391619e424ceb8ba7953acdc7e592b3dd9b0ac0))


### Bug Fixes

* **aman:** align flight information and expose holding EAT ([#940](https://github.com/flightstrips/FlightStrips/issues/940)) ([16f522b](https://github.com/flightstrips/FlightStrips/commit/16f522b942ca3b30f2825b1271888cbd788ece8b))
* **aman:** preserve holding EATs and repair release order ([#933](https://github.com/flightstrips/FlightStrips/issues/933)) ([4ce9bef](https://github.com/flightstrips/FlightStrips/commit/4ce9befb150ad8844a4932deeb0d1e4552abd081))
* **aman:** stabilize predictions while preserving automatic STAR promotion ([#939](https://github.com/flightstrips/FlightStrips/issues/939)) ([01bea82](https://github.com/flightstrips/FlightStrips/commit/01bea82b5d71d0a2e67d351efa73054ab22ce658))
* **cdm:** flag only departures more than ten minutes early ([#946](https://github.com/flightstrips/FlightStrips/issues/946)) ([5820473](https://github.com/flightstrips/FlightStrips/commit/58204733a2d0b1166c1a48ed8ebcc0ec79f26818))
* lower log levels for expected events and rejections ([#935](https://github.com/flightstrips/FlightStrips/issues/935)) ([2b917e8](https://github.com/flightstrips/FlightStrips/commit/2b917e8a1ff8b1f95d96d18b91b33512eeec67a3))

## [3.4.2](https://github.com/flightstrips/FlightStrips/compare/backend/v3.4.1...backend/v3.4.2) (2026-10-19)


### Bug Fixes

* **aman:** recover stalled predictions and accept fresh positions ([#931](https://github.com/flightstrips/FlightStrips/issues/931)) ([74bb5dc](https://github.com/flightstrips/FlightStrips/commit/74bb5dcbde1e1f94c8839921b3178ed90414bbf8))

## [3.4.1](https://github.com/flightstrips/FlightStrips/compare/backend/v3.4.0...backend/v3.4.1) (2026-10-18)


### Bug Fixes

* **cdm:** tolerate delayed vIFF flight processing ([#922](https://github.com/flightstrips/FlightStrips/issues/922)) ([f54e80e](https://github.com/flightstrips/FlightStrips/commit/f54e80e7250ef3bdaff6cd13b9d06d460c5b1203))

## [3.4.0](https://github.com/flightstrips/FlightStrips/compare/backend/v3.3.0...backend/v3.4.0) (2026-10-18)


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

* **aman:** restore approach buffer prediction freshness ([#921](https://github.com/flightstrips/FlightStrips/issues/921)) ([650579b](https://github.com/flightstrips/FlightStrips/commit/650579b12f9dc157415a3d8f4b8289d2dbd8f011))
* **cdm:** enforce departure timing and authoritative CTOT updates ([#913](https://github.com/flightstrips/FlightStrips/issues/913)) ([ee02c52](https://github.com/flightstrips/FlightStrips/commit/ee02c5280d9c41b9da481c4abbbd1a55c5037f48))
* **clearance:** align ownership and PDC frequency with staffing ([#883](https://github.com/flightstrips/FlightStrips/issues/883)) ([b3ff67b](https://github.com/flightstrips/FlightStrips/commit/b3ff67b816854480ec179dee3a12c3fc29999910))
* fill AMAN spacing gaps and restore plugin UTF-8 filtering ([#920](https://github.com/flightstrips/FlightStrips/issues/920)) ([b72459c](https://github.com/flightstrips/FlightStrips/commit/b72459c3fba9ca7cd6a081ee6cdfc16af9dac898))
* **pdc:** validate Hoppie responses and trace clearance delivery ([#914](https://github.com/flightstrips/FlightStrips/issues/914)) ([53f74b4](https://github.com/flightstrips/FlightStrips/commit/53f74b4be0db4053191f298fc06ad67c2546da3f))
* **strip:** refine scope controls and landing clearance interactions ([#896](https://github.com/flightstrips/FlightStrips/issues/896)) ([b3c8fa9](https://github.com/flightstrips/FlightStrips/commit/b3c8fa95f60f602c3ebff661a410d7d966a9db6d))
* **strip:** respect primary ownership and carried handover frequencies ([#915](https://github.com/flightstrips/FlightStrips/issues/915)) ([ae85f6f](https://github.com/flightstrips/FlightStrips/commit/ae85f6f4f366d771c657faf0c8416ce26f8e1255))

## [3.3.0](https://github.com/flightstrips/FlightStrips/compare/backend/v3.2.0...backend/v3.3.0) (2026-10-09)


### Features

* add SEQ PLN scope ([#860](https://github.com/flightstrips/FlightStrips/issues/860)) ([df1af26](https://github.com/flightstrips/FlightStrips/commit/df1af263401b3e093003bcfa18e4c7fcd97b71c7))
* **aman:** reduce arrival delay and restore STAR order ([#849](https://github.com/flightstrips/FlightStrips/issues/849)) ([f7c6e49](https://github.com/flightstrips/FlightStrips/commit/f7c6e49d101f5b9193e6df8267151be695b6780f))
* **cdm:** add de-icing workflow and controller UI polish ([#858](https://github.com/flightstrips/FlightStrips/issues/858)) ([9373bb3](https://github.com/flightstrips/FlightStrips/commit/9373bb3ef2512ffb60d17f01cc018ff52d88072e))
* **strip:** add EAT and shared scratch pad tag items ([#853](https://github.com/flightstrips/FlightStrips/issues/853)) ([6c9c33d](https://github.com/flightstrips/FlightStrips/commit/6c9c33d6781ba30e03249b39e4fee3c4646fbdff))
* **strip:** restyle bays, strips and dialogs with bevelled look ([#857](https://github.com/flightstrips/FlightStrips/issues/857)) ([117c7eb](https://github.com/flightstrips/FlightStrips/commit/117c7ebd0d47eb7151a722d4e1f4e17e5e520c4c))


### Bug Fixes

* **aman:** handle STAR changes, diversions, and session exclusions ([#855](https://github.com/flightstrips/FlightStrips/issues/855)) ([0a4526e](https://github.com/flightstrips/FlightStrips/commit/0a4526eca304112b843c3ab60d0ab17ddf06aab7))
* **aman:** preserve holding admission and handle actual cancellations ([#850](https://github.com/flightstrips/FlightStrips/issues/850)) ([1669466](https://github.com/flightstrips/FlightStrips/commit/1669466dc8d5b18854b8f54516e2bd3aa210ee15))
* **aman:** restore demand-aware per-STAR spacing ([#854](https://github.com/flightstrips/FlightStrips/issues/854)) ([e7ab21b](https://github.com/flightstrips/FlightStrips/commit/e7ab21bd56bcb08b5b8ee3ac65e64575862335ea))
* **cdm:** harden exports and log pushback timing decisions ([#852](https://github.com/flightstrips/FlightStrips/issues/852)) ([4872819](https://github.com/flightstrips/FlightStrips/commit/4872819ca240f2734d9378f59fb67d5ac916cf86))
* **cdm:** sync vIFF CTOT and regulation without restoring cancelled slots ([#851](https://github.com/flightstrips/FlightStrips/issues/851)) ([c6a439c](https://github.com/flightstrips/FlightStrips/commit/c6a439ca356fa5f0ebc707fbdd8c6db419fa0a64))

## [3.2.0](https://github.com/flightstrips/FlightStrips/compare/backend/v3.1.2...backend/v3.2.0) (2026-10-05)


### Features

* **aman:** add FMP control for EuroScope EAT writeback ([#843](https://github.com/flightstrips/FlightStrips/issues/843)) ([de08cbb](https://github.com/flightstrips/FlightStrips/commit/de08cbb8eab6c7af9c339c4233c3fd565b805e6a))


### Bug Fixes

* **aman:** align flight information with the design and timing data ([#845](https://github.com/flightstrips/FlightStrips/issues/845)) ([108cce9](https://github.com/flightstrips/FlightStrips/commit/108cce9cb081437fa1f47cf5408db8d0b8809a2c))

## [3.1.2](https://github.com/flightstrips/FlightStrips/compare/backend/v3.1.1...backend/v3.1.2) (2026-10-04)


### Bug Fixes

* **aman:** stabilize arrival guidance and isolate session queues ([#842](https://github.com/flightstrips/FlightStrips/issues/842)) ([6935e16](https://github.com/flightstrips/FlightStrips/commit/6935e16a9931e00c14c6c5249a6e7731e26dc73e))
* correct CDM timing and recover controller sessions ([#839](https://github.com/flightstrips/FlightStrips/issues/839)) ([3e25066](https://github.com/flightstrips/FlightStrips/commit/3e25066224831f7098bcf8105b025117e407932f))

## [3.1.1](https://github.com/flightstrips/FlightStrips/compare/backend/v3.1.0...backend/v3.1.1) (2026-10-04)


### Bug Fixes

* **aman:** estimate airborne traffic from fresh position ([#792](https://github.com/flightstrips/FlightStrips/issues/792)) ([e4b17b2](https://github.com/flightstrips/FlightStrips/commit/e4b17b252b6c058340497a44932421be2848ea89))
* **aman:** retain session timing and restore holding updates ([#838](https://github.com/flightstrips/FlightStrips/issues/838)) ([718ceb9](https://github.com/flightstrips/FlightStrips/commit/718ceb9eb571b146bcd99e4f75c87b08ad0b351e))
* **aman:** send holding EAT on first entry detection ([#790](https://github.com/flightstrips/FlightStrips/issues/790)) ([14a18c0](https://github.com/flightstrips/FlightStrips/commit/14a18c0b9c4b3318b0b124588330596a334d6a8c))
* **aman:** sequence holding releases in arrival order ([#794](https://github.com/flightstrips/FlightStrips/issues/794)) ([50e723c](https://github.com/flightstrips/FlightStrips/commit/50e723cb0f412fe54dde99b03f15ea4b399a26b0))
* **aman:** update EKCH terminal data for AIRAC 2610 ([#831](https://github.com/flightstrips/FlightStrips/issues/831)) ([418d610](https://github.com/flightstrips/FlightStrips/commit/418d6106034e5474d489f7057f38c8fe03b321d5))
* **cdm:** recalculate pushback timing after startup ([#793](https://github.com/flightstrips/FlightStrips/issues/793)) ([da28ef2](https://github.com/flightstrips/FlightStrips/commit/da28ef23298b3592a2aa9a5e79c14ea36d2ec421))

## [3.1.0](https://github.com/flightstrips/FlightStrips/compare/backend/v3.0.0...backend/v3.1.0) (2026-09-28)


### Features

* **aman:** disable same STAR spacing at EKCH ([#788](https://github.com/flightstrips/FlightStrips/issues/788)) ([2b21c29](https://github.com/flightstrips/FlightStrips/commit/2b21c299f3d60092c350fbb33cf0d10d3424c753))

## [3.0.0](https://github.com/flightstrips/FlightStrips/compare/backend/v2.3.0...backend/v3.0.0) (2026-09-28)


### ⚠ BREAKING CHANGES

* **aman:** Existing persisted AMAN sessions are cleared because generated flight identities and CID-backed projections are no longer supported.

### Features

* **aman:** promote stable arrivals into available slots ([#777](https://github.com/flightstrips/FlightStrips/issues/777)) ([385e0f9](https://github.com/flightstrips/FlightStrips/commit/385e0f9bad6174589f362b03e9faca63f0c605c5))
* **aman:** use callsigns for EuroScope-only operation ([#780](https://github.com/flightstrips/FlightStrips/issues/780)) ([3172fb0](https://github.com/flightstrips/FlightStrips/commit/3172fb090bf17e5c102de98760ef043087819df2))
* **cdm:** apply issue 779 timing and vIFF updates ([#785](https://github.com/flightstrips/FlightStrips/issues/785)) ([f5af428](https://github.com/flightstrips/FlightStrips/commit/f5af428a5a5ddb8cf73e4d3739e9a434e055aca9))
* **strip:** restore tactical runway timers and square SI cells ([#787](https://github.com/flightstrips/FlightStrips/issues/787)) ([1aa62e8](https://github.com/flightstrips/FlightStrips/commit/1aa62e8b2c77045836108a4c77473877227d5f9b))


### Bug Fixes

* **aman:** retain holding EATs across ownership changes ([#778](https://github.com/flightstrips/FlightStrips/issues/778)) ([bb3daaf](https://github.com/flightstrips/FlightStrips/commit/bb3daaf75b1524f08be0b881b7ea8715c835ab94))
* **websocket:** batch positions without blocking strip operations ([#775](https://github.com/flightstrips/FlightStrips/issues/775)) ([1099c6b](https://github.com/flightstrips/FlightStrips/commit/1099c6bb4d108976d4b35a08abb62f0fde939cad))

## [2.3.0](https://github.com/flightstrips/FlightStrips/compare/backend/v2.2.12...backend/v2.3.0) (2026-09-21)


### Features

* **aman:** match flight detail design ([#773](https://github.com/flightstrips/FlightStrips/issues/773)) ([7f05550](https://github.com/flightstrips/FlightStrips/commit/7f05550857eb01deb5fcbd64fe3159ebcbadc2d4))


### Bug Fixes

* **aman:** use live prediction for gain-loss guidance ([#772](https://github.com/flightstrips/FlightStrips/issues/772)) ([558d08a](https://github.com/flightstrips/FlightStrips/commit/558d08a94a5348d40eb6348960478ec53a8908dc))

## [2.2.12](https://github.com/flightstrips/FlightStrips/compare/backend/v2.2.11...backend/v2.2.12) (2026-09-21)


### Bug Fixes

* **aman:** align active flight uniqueness with callsigns ([#770](https://github.com/flightstrips/FlightStrips/issues/770)) ([2115868](https://github.com/flightstrips/FlightStrips/commit/21158683a9221fc3a06660530f2722c9bf7871fd))

## [2.2.11](https://github.com/flightstrips/FlightStrips/compare/backend/v2.2.10...backend/v2.2.11) (2026-09-20)


### Bug Fixes

* **strip:** skip routes for remote departures ([#769](https://github.com/flightstrips/FlightStrips/issues/769)) ([16b55ba](https://github.com/flightstrips/FlightStrips/commit/16b55ba9468a39a20fffa5384155dfca780a1813))

## [2.2.10](https://github.com/flightstrips/FlightStrips/compare/backend/v2.2.9...backend/v2.2.10) (2026-09-20)


### Bug Fixes

* **strip:** report TopSky holds reliably ([#763](https://github.com/flightstrips/FlightStrips/issues/763)) ([74c6f76](https://github.com/flightstrips/FlightStrips/commit/74c6f76c826b21dfa49d0026e8edbac2159f4fd1))

## [2.2.9](https://github.com/flightstrips/FlightStrips/compare/backend/v2.2.8...backend/v2.2.9) (2026-09-17)


### Bug Fixes

* **pdc:** enforce SID family restrictions ([#762](https://github.com/flightstrips/FlightStrips/issues/762)) ([70f5452](https://github.com/flightstrips/FlightStrips/commit/70f5452a63da7250a898ae41e0fd1b9d784ed1b3))
* **strip:** reduce database work for burst and operational updates ([#760](https://github.com/flightstrips/FlightStrips/issues/760)) ([c765674](https://github.com/flightstrips/FlightStrips/commit/c765674ed32cd5a5f65c2a1d05a08c7e1ee4b490))

## [2.2.8](https://github.com/flightstrips/FlightStrips/compare/backend/v2.2.7...backend/v2.2.8) (2026-09-15)


### Bug Fixes

* **aman:** match flights by callsign and preserve gain-loss tags ([#758](https://github.com/flightstrips/FlightStrips/issues/758)) ([1657909](https://github.com/flightstrips/FlightStrips/commit/1657909071ebb7b165165cc10efec6a6bc0b4e97))
* **strip:** improve aircraft position throughput with ordered dispatch ([#756](https://github.com/flightstrips/FlightStrips/issues/756)) ([3e803de](https://github.com/flightstrips/FlightStrips/commit/3e803debd595cd8aee3400c78dbff34ae7bce479))

## [2.2.7](https://github.com/flightstrips/FlightStrips/compare/backend/v2.2.6...backend/v2.2.7) (2026-09-15)


### Bug Fixes

* **aman:** hide gain loss guidance in holds and TMA ([#755](https://github.com/flightstrips/FlightStrips/issues/755)) ([79c2c83](https://github.com/flightstrips/FlightStrips/commit/79c2c83a899a26ffe75dde010654bb751c3e2315))
* **session:** reduce sync database work and preserve authoritative updates ([#753](https://github.com/flightstrips/FlightStrips/issues/753)) ([17860db](https://github.com/flightstrips/FlightStrips/commit/17860db85ddf2ee3a4c61da7d0e9a52ae64e3f8e))

## [2.2.6](https://github.com/flightstrips/FlightStrips/compare/backend/v2.2.5...backend/v2.2.6) (2026-09-14)


### Bug Fixes

* **session:** release waiting frontends after EuroScope sync ([#751](https://github.com/flightstrips/FlightStrips/issues/751)) ([2cea42a](https://github.com/flightstrips/FlightStrips/commit/2cea42aea7ea895ae7cc1f5efaf7a731de7499cc))

## [2.2.5](https://github.com/flightstrips/FlightStrips/compare/backend/v2.2.4...backend/v2.2.5) (2026-09-14)


### Bug Fixes

* **session:** prefer EKCH A TWR as EuroScope master ([#746](https://github.com/flightstrips/FlightStrips/issues/746)) ([8836490](https://github.com/flightstrips/FlightStrips/commit/8836490a7a6a821d7b6d328b93c3c935da78cfb8))

## [2.2.4](https://github.com/flightstrips/FlightStrips/compare/backend/v2.2.3...backend/v2.2.4) (2026-09-14)


### Bug Fixes

* **websocket:** limit controller update fanout ([#747](https://github.com/flightstrips/FlightStrips/issues/747)) ([923356b](https://github.com/flightstrips/FlightStrips/commit/923356b8ba120b2470d0b9341d5856c0e55bf27a))

## [2.2.3](https://github.com/flightstrips/FlightStrips/compare/backend/v2.2.2...backend/v2.2.3) (2026-09-14)


### Bug Fixes

* **aman:** reconcile unchanged holding clearances ([#743](https://github.com/flightstrips/FlightStrips/issues/743)) ([08eaf16](https://github.com/flightstrips/FlightStrips/commit/08eaf16b8d483101db081a544c222325d008dcbc))
* **aman:** retain arrival timing during vectors ([#741](https://github.com/flightstrips/FlightStrips/issues/741)) ([d291ff6](https://github.com/flightstrips/FlightStrips/commit/d291ff62a1af5b1e356044341d02990411352c8f))
* **websocket:** prevent stand update queue floods ([#744](https://github.com/flightstrips/FlightStrips/issues/744)) ([0b1dab2](https://github.com/flightstrips/FlightStrips/commit/0b1dab2c00cb1d0ff9eef2e84c332981fcca5bf9))
* **websocket:** reduce aircraft position handler load ([#745](https://github.com/flightstrips/FlightStrips/issues/745)) ([eee3847](https://github.com/flightstrips/FlightStrips/commit/eee38474bbf39a9a184c139b379d8386494bf32c))

## [2.2.2](https://github.com/flightstrips/FlightStrips/compare/backend/v2.2.1...backend/v2.2.2) (2026-09-14)


### Bug Fixes

* **aman:** always mark EuroScope payloads authoritative ([#739](https://github.com/flightstrips/FlightStrips/issues/739)) ([4f1a484](https://github.com/flightstrips/FlightStrips/commit/4f1a4840368d045744de5c3718683b6a65244207))

## [2.2.1](https://github.com/flightstrips/FlightStrips/compare/backend/v2.2.0...backend/v2.2.1) (2026-09-14)


### Bug Fixes

* **aman:** ignore already retired VATSIM identities ([#736](https://github.com/flightstrips/FlightStrips/issues/736)) ([3ecc064](https://github.com/flightstrips/FlightStrips/commit/3ecc0648a4f92e46d1c18333b6516b31f3cbd3d0))
* **aman:** keep default rate available for overload prediction ([#738](https://github.com/flightstrips/FlightStrips/issues/738)) ([24449e8](https://github.com/flightstrips/FlightStrips/commit/24449e8134aa5f54700dc01b20f5017f89e8bfd4))
* **aman:** match route facts by callsign ([#735](https://github.com/flightstrips/FlightStrips/issues/735)) ([6985368](https://github.com/flightstrips/FlightStrips/commit/6985368c3cd0b9a4cf57c542bb0380767df9024a))

## [2.2.0](https://github.com/flightstrips/FlightStrips/compare/backend/v2.1.0...backend/v2.2.0) (2026-09-14)


### Features

* **session:** prioritize EuroScope master selection ([#507](https://github.com/flightstrips/FlightStrips/issues/507)) ([b1c1d51](https://github.com/flightstrips/FlightStrips/commit/b1c1d51e24b715bfbd8dbec89a98379b6ffd93bd))


### Bug Fixes

* **aman:** accept weather profiles completed after cycle start ([#728](https://github.com/flightstrips/FlightStrips/issues/728)) ([47017a7](https://github.com/flightstrips/FlightStrips/commit/47017a7d9615b33f5b50ba3653a7c8fc62baaa6d))
* **aman:** align timeline gaps and target details ([#731](https://github.com/flightstrips/FlightStrips/issues/731)) ([a1a96f3](https://github.com/flightstrips/FlightStrips/commit/a1a96f3e46af8a6f81d1e9b7e60447e229808cfe))
* **aman:** handle incompatible flights during runway changes ([#730](https://github.com/flightstrips/FlightStrips/issues/730)) ([f27ec90](https://github.com/flightstrips/FlightStrips/commit/f27ec909cbee2bcbcc70fc9e135b08b43f01399a))
* **aman:** retry reconciliation revision conflicts ([#732](https://github.com/flightstrips/FlightStrips/issues/732)) ([98b8a4c](https://github.com/flightstrips/FlightStrips/commit/98b8a4c056d39cf8d878006b39583ced0eb1e7df))

## [2.1.0](https://github.com/flightstrips/FlightStrips/compare/backend/v2.0.0...backend/v2.1.0) (2026-09-13)


### Features

* **aman:** accept and reject coordination requests ([#686](https://github.com/flightstrips/FlightStrips/issues/686)) ([6ac8122](https://github.com/flightstrips/FlightStrips/commit/6ac812249ab37b72b30924cbd9e6616e3927688e))
* **aman:** add active runway group state contract ([#610](https://github.com/flightstrips/FlightStrips/issues/610)) ([ad156f0](https://github.com/flightstrips/FlightStrips/commit/ad156f02131e5520be2e863ba062dd36b0e8ff3e))
* **aman:** add atomic active runway command ([#617](https://github.com/flightstrips/FlightStrips/issues/617)) ([0b33516](https://github.com/flightstrips/FlightStrips/commit/0b335165d364634b5460eb3aa9bdf8532e33d4b4))
* **aman:** add audited flight disposition commands ([#682](https://github.com/flightstrips/FlightStrips/issues/682)) ([8fb3c17](https://github.com/flightstrips/FlightStrips/commit/8fb3c179763e027a783fb3143ff424d5958f363b))
* **aman:** add audited manual grid placement ([#688](https://github.com/flightstrips/FlightStrips/issues/688)) ([8ccd925](https://github.com/flightstrips/FlightStrips/commit/8ccd925aff253de1db1bad2a2e208eb495a703f6))
* **aman:** add authoritative flight recompute command ([#656](https://github.com/flightstrips/FlightStrips/issues/656)) ([dd0635a](https://github.com/flightstrips/FlightStrips/commit/dd0635a6052b918f37a00556bdd0aecd2168248b))
* **aman:** add authorized runway settings controls ([#699](https://github.com/flightstrips/FlightStrips/issues/699)) ([d50e2f6](https://github.com/flightstrips/FlightStrips/commit/d50e2f67e00db251f32d60ceb3352cbc9edfd747))
* **aman:** add confirmed audited flight removal ([#704](https://github.com/flightstrips/FlightStrips/issues/704)) ([b2c3bdd](https://github.com/flightstrips/FlightStrips/commit/b2c3bdd3c33779bd5b771caa78f011a968c4b9b8))
* **aman:** add coordination request aggregate ([#672](https://github.com/flightstrips/FlightStrips/issues/672)) ([a3a21a6](https://github.com/flightstrips/FlightStrips/commit/a3a21a6a7530aa87dc026d7e702e61f3bc8e2dfb))
* **aman:** add DSEQ transport and controls ([#687](https://github.com/flightstrips/FlightStrips/issues/687)) ([8d1c2ac](https://github.com/flightstrips/FlightStrips/commit/8d1c2ac394379115161e0547f1b1968030fb1479))
* **aman:** add feeder-fix ETA state ([#633](https://github.com/flightstrips/FlightStrips/issues/633)) ([383cec0](https://github.com/flightstrips/FlightStrips/commit/383cec05939b4002daf6c9117248ace36e666fe5))
* **aman:** add GAP command transport ([#693](https://github.com/flightstrips/FlightStrips/issues/693)) ([22fe1a8](https://github.com/flightstrips/FlightStrips/commit/22fe1a834921a02c2ce1a53f74b932599f0aead1))
* **aman:** add GAP controls and timeline rendering ([#697](https://github.com/flightstrips/FlightStrips/issues/697)) ([bab70cf](https://github.com/flightstrips/FlightStrips/commit/bab70cfba133b39ad7b52ec027a443002c248cb8))
* **aman:** add idempotent runway gap commands ([#674](https://github.com/flightstrips/FlightStrips/issues/674)) ([1664579](https://github.com/flightstrips/FlightStrips/commit/16645797f1e3b7c42dda9dee8bdb688b5cdba8e1))
* **aman:** add local timeline selection ([#665](https://github.com/flightstrips/FlightStrips/issues/665)) ([cbadfa5](https://github.com/flightstrips/FlightStrips/commit/cbadfa5325286f7bda9b02ad9429eb27259d8adb))
* **aman:** add manual feeder ETA commands ([#651](https://github.com/flightstrips/FlightStrips/issues/651)) ([505f422](https://github.com/flightstrips/FlightStrips/commit/505f4226840742605469649ba80b88f1e988d164))
* **aman:** add offline VATSIM replay controls ([#714](https://github.com/flightstrips/FlightStrips/issues/714)) ([9971d54](https://github.com/flightstrips/FlightStrips/commit/9971d5454110ea645ebd7b2c1f4922ac2eea34bf))
* **aman:** add protected flight runway changes ([#661](https://github.com/flightstrips/FlightStrips/issues/661)) ([51e3513](https://github.com/flightstrips/FlightStrips/commit/51e35136048c4498e8291410dde7a29be6884286))
* **aman:** add runway closure commands and expiry ([#695](https://github.com/flightstrips/FlightStrips/issues/695)) ([c62e151](https://github.com/flightstrips/FlightStrips/commit/c62e1515977732e04a6284b6da076bb90c85cd76))
* **aman:** aggregate current warning snapshot ([#655](https://github.com/flightstrips/FlightStrips/issues/655)) ([b244708](https://github.com/flightstrips/FlightStrips/commit/b2447086f0ca0f07277ab7abb929f4dbecdfba8c))
* **aman:** carry STAR-family policies into sequencing ([#635](https://github.com/flightstrips/FlightStrips/issues/635)) ([2af3b23](https://github.com/flightstrips/FlightStrips/commit/2af3b23a4799ffb3575caf3ee016a1a0bdf3fc11))
* **aman:** configure spacing by STAR family ([#632](https://github.com/flightstrips/FlightStrips/issues/632)) ([02417f0](https://github.com/flightstrips/FlightStrips/commit/02417f0f0d7d2dc10e5f2f024f1fca527652cde5)), closes [#555](https://github.com/flightstrips/FlightStrips/issues/555) [#605](https://github.com/flightstrips/FlightStrips/issues/605)
* **aman:** configure timeline mappings ([#662](https://github.com/flightstrips/FlightStrips/issues/662)) ([cf56242](https://github.com/flightstrips/FlightStrips/commit/cf56242d221e822f0509e6ffb8677c22fa400185))
* **aman:** derive holding feeder-fix ETA ([#639](https://github.com/flightstrips/FlightStrips/issues/639)) ([841765a](https://github.com/flightstrips/FlightStrips/commit/841765ac96eede7183b733515f739f1a65cc5791))
* **aman:** derive route feeder-fix ETA ([#636](https://github.com/flightstrips/FlightStrips/issues/636)) ([9688cf6](https://github.com/flightstrips/FlightStrips/commit/9688cf648a604c6b26fe23a2aebe54ff9679dddf))
* **aman:** displace protected traffic from runway gaps ([#680](https://github.com/flightstrips/FlightStrips/issues/680)) ([a174b74](https://github.com/flightstrips/FlightStrips/commit/a174b744a16a47fa7cecd4d02baa63b0d2b94d05))
* **aman:** drive Stable from feeder-fix ETA ([#641](https://github.com/flightstrips/FlightStrips/issues/641)) ([ccf8795](https://github.com/flightstrips/FlightStrips/commit/ccf87954deed2ba882868941528e8993344b8da8))
* **aman:** exclude desequenced flights from allocation ([#676](https://github.com/flightstrips/FlightStrips/issues/676)) ([366306d](https://github.com/flightstrips/FlightStrips/commit/366306d4fce333fa3951cad5be15d95368b1fe3b))
* **aman:** expose explicit terminal identities ([#631](https://github.com/flightstrips/FlightStrips/issues/631)) ([86b7ae9](https://github.com/flightstrips/FlightStrips/commit/86b7ae9ae26fde23165519825e064a6946192d89))
* **aman:** expose holding information read model ([#625](https://github.com/flightstrips/FlightStrips/issues/625)) ([b1dd381](https://github.com/flightstrips/FlightStrips/commit/b1dd381939e673d429cccf26d158c38bb4e919bb))
* **aman:** freeze Superstable from feeder ETA ([#643](https://github.com/flightstrips/FlightStrips/issues/643)) ([6c8e85f](https://github.com/flightstrips/FlightStrips/commit/6c8e85f2ac23ecd582d50feaf702aa418d268022))
* **aman:** ingest authoritative holding clearance facts ([#609](https://github.com/flightstrips/FlightStrips/issues/609)) ([3df3bce](https://github.com/flightstrips/FlightStrips/commit/3df3bcea5e6ade200270f342d6b8c29e5df0d21d))
* **aman:** merge runway gap intervals ([#667](https://github.com/flightstrips/FlightStrips/issues/667)) ([5cef11d](https://github.com/flightstrips/FlightStrips/commit/5cef11d3ba6e200f170683bff909c1a2ad99072b))
* **aman:** normalize runway closure inputs ([#691](https://github.com/flightstrips/FlightStrips/issues/691)) ([8e98d1f](https://github.com/flightstrips/FlightStrips/commit/8e98d1f22459eed44968597ed806f6d772daf916))
* **aman:** normalize runway gap intervals ([#664](https://github.com/flightstrips/FlightStrips/issues/664)) ([f634cdb](https://github.com/flightstrips/FlightStrips/commit/f634cdbc6c74cedd3b9e53649defa82647296efc))
* **aman:** persist holding clearance facts ([#615](https://github.com/flightstrips/FlightStrips/issues/615)) ([4d6f052](https://github.com/flightstrips/FlightStrips/commit/4d6f052ab283dbfda0c9c0f93e7e2d1bc244ea4f))
* **aman:** persist manual feeder ETA overrides ([#647](https://github.com/flightstrips/FlightStrips/issues/647)) ([f048b72](https://github.com/flightstrips/FlightStrips/commit/f048b72d6ce18453153c67c36473216b38eb0c76))
* **aman:** persist runway capacity reservations ([#692](https://github.com/flightstrips/FlightStrips/issues/692)) ([cba90bc](https://github.com/flightstrips/FlightStrips/commit/cba90bc450d07ee95cf8936ea498e57ed4c07922))
* **aman:** persist runway closure intervals ([#685](https://github.com/flightstrips/FlightStrips/issues/685)) ([29240bb](https://github.com/flightstrips/FlightStrips/commit/29240bb042b510949fe8f9e83be3ee2c9ac1ffac))
* **aman:** persist runway gap intervals ([#660](https://github.com/flightstrips/FlightStrips/issues/660)) ([407689c](https://github.com/flightstrips/FlightStrips/commit/407689c8334c4b26f84f6d40695e46be14988a7d))
* **aman:** persist sequence disposition ([#671](https://github.com/flightstrips/FlightStrips/issues/671)) ([1f8191c](https://github.com/flightstrips/FlightStrips/commit/1f8191cabba77d3e3eae3334eaf19468835a5be8))
* **aman:** persist terminal path identities ([#624](https://github.com/flightstrips/FlightStrips/issues/624)) ([e9fb8f2](https://github.com/flightstrips/FlightStrips/commit/e9fb8f21cae565f97057a5bc759d9f5f0598b393))
* **aman:** project active runway set to V1 ([#649](https://github.com/flightstrips/FlightStrips/issues/649)) ([9c1be50](https://github.com/flightstrips/FlightStrips/commit/9c1be50cad066b7983da4672923854dfb272a6df))
* **aman:** project authoritative header state ([#690](https://github.com/flightstrips/FlightStrips/issues/690)) ([496786a](https://github.com/flightstrips/FlightStrips/commit/496786a51d1b79dc92b573920e4c3ba64d736f94))
* **aman:** project requests to tracking controller ([#681](https://github.com/flightstrips/FlightStrips/issues/681)) ([9acbc46](https://github.com/flightstrips/FlightStrips/commit/9acbc46217bcbf15ba3530d05afc1b7b693d297d))
* **aman:** publish current warnings in V1 state ([#673](https://github.com/flightstrips/FlightStrips/issues/673)) ([6190fd3](https://github.com/flightstrips/FlightStrips/commit/6190fd3d0c3fde6d27bbc8c4fafe9d88b132aacc))
* **aman:** reconcile active runway assignments ([#623](https://github.com/flightstrips/FlightStrips/issues/623)) ([64eaa3a](https://github.com/flightstrips/FlightStrips/commit/64eaa3ae267b3d5b831f7e75d70e82ff3ea3508f))
* **aman:** resolve holding EAT times in UTC ([#621](https://github.com/flightstrips/FlightStrips/issues/621)) ([5e661ee](https://github.com/flightstrips/FlightStrips/commit/5e661eeaedba0cf5c9d47519f36bc4e1281bb8d2))
* **aman:** submit coordination requests ([#677](https://github.com/flightstrips/FlightStrips/issues/677)) ([be551e4](https://github.com/flightstrips/FlightStrips/commit/be551e4e934b468ce1c2def72ec6ada3c89f8b9e))
* **aman:** write holding release times to TopSky ([#725](https://github.com/flightstrips/FlightStrips/issues/725)) ([d865262](https://github.com/flightstrips/FlightStrips/commit/d865262273de30bd7036ca5b975f7583e9cff28d))
* **capacity:** add Extra Flight controls and overlays ([#711](https://github.com/flightstrips/FlightStrips/issues/711)) ([b4db593](https://github.com/flightstrips/FlightStrips/commit/b4db5939f780cd321cf52a2e7b4b5905b09bcf12))
* **capacity:** reserve extra flight opportunities ([#708](https://github.com/flightstrips/FlightStrips/issues/708)) ([18bdd00](https://github.com/flightstrips/FlightStrips/commit/18bdd00fe333f238dd61fa80a390f6ed183f44ee))
* **closure:** add runway closure controls and overlays ([#706](https://github.com/flightstrips/FlightStrips/issues/706)) ([5227b6d](https://github.com/flightstrips/FlightStrips/commit/5227b6dd64c5b58ac6525d2d11ddb5bd59fa87ab))
* **closure:** enforce runway closure capacity ([#703](https://github.com/flightstrips/FlightStrips/issues/703)) ([ea363d7](https://github.com/flightstrips/FlightStrips/commit/ea363d720a9e1f2d5aaa6b60ccd748dee8cc6c2b))
* **coordination:** add controller decision inbox ([#702](https://github.com/flightstrips/FlightStrips/issues/702)) ([89f5604](https://github.com/flightstrips/FlightStrips/commit/89f56048ea9dc480214f950ecd61fcfa682490a9))
* **coordination:** add FMP request dialog ([#698](https://github.com/flightstrips/FlightStrips/issues/698)) ([c8ee934](https://github.com/flightstrips/FlightStrips/commit/c8ee934d3d4f333b0756d386d8f91d033171d9df))
* **coordination:** correlate accepted requests with clearances ([#709](https://github.com/flightstrips/FlightStrips/issues/709)) ([f228c04](https://github.com/flightstrips/FlightStrips/commit/f228c047e0697fedbff8a3171349bb751f4ee5bd))
* **coordination:** expire pending requests on lifecycle changes ([#694](https://github.com/flightstrips/FlightStrips/issues/694)) ([389e466](https://github.com/flightstrips/FlightStrips/commit/389e46693e1dbbc2b78b04353dfa75e2c240c979))
* **coordination:** transfer pending requests on handoff ([#689](https://github.com/flightstrips/FlightStrips/issues/689)) ([4a22787](https://github.com/flightstrips/FlightStrips/commit/4a22787399daa7e299244148a27bd9e1214a4a4f))
* exclude runway gaps from sequence capacity ([#670](https://github.com/flightstrips/FlightStrips/issues/670)) ([e54aac0](https://github.com/flightstrips/FlightStrips/commit/e54aac0f373277c7dafe3f8af52e07ec9bbc6a88))
* **sequence:** configure per-family holding order policy ([#654](https://github.com/flightstrips/FlightStrips/issues/654)) ([f17b3ee](https://github.com/flightstrips/FlightStrips/commit/f17b3ee5b68b5cd54a6615adee93ec882b672c55))
* **sequence:** enforce per-family STAR spacing ([#638](https://github.com/flightstrips/FlightStrips/issues/638)) ([fd8324a](https://github.com/flightstrips/FlightStrips/commit/fd8324aa19c7727f81f1ffe0e0a7b1cbbf7f0962))
* **sequence:** gate holding order by family policy ([#663](https://github.com/flightstrips/FlightStrips/issues/663)) ([e7995ae](https://github.com/flightstrips/FlightStrips/commit/e7995ae843929fd9cbdf51bcc2bc97d4c2620a23))
* **sequence:** persist protected same-STAR conflicts ([#652](https://github.com/flightstrips/FlightStrips/issues/652)) ([881ea91](https://github.com/flightstrips/FlightStrips/commit/881ea91383b44d156759d6f82068b85da2db0d33))
* **sequence:** propagate per-family holding policy ([#658](https://github.com/flightstrips/FlightStrips/issues/658)) ([ceae50b](https://github.com/flightstrips/FlightStrips/commit/ceae50bef5ec7f735a8b001eb765683fe7df8eb5))
* **terminal:** configure EKCH feeder durations ([#619](https://github.com/flightstrips/FlightStrips/issues/619)) ([1fb5cba](https://github.com/flightstrips/FlightStrips/commit/1fb5cbaa723fc0129bdfb76d49c3a82f8b4eaa62))
* **terminal:** configure STAR and feeder identities ([#611](https://github.com/flightstrips/FlightStrips/issues/611)) ([269ca60](https://github.com/flightstrips/FlightStrips/commit/269ca60b24ba11be52f1e969ea52852d65c33b4f))
* **terminal:** separate STAR and feeder identities ([#607](https://github.com/flightstrips/FlightStrips/issues/607)) ([d15901e](https://github.com/flightstrips/FlightStrips/commit/d15901e08ed457ab77ea5b7d598ef7acd28a33dc))
* **tma:** freeze arrivals on fresh volume entry ([#666](https://github.com/flightstrips/FlightStrips/issues/666)) ([5c0b899](https://github.com/flightstrips/FlightStrips/commit/5c0b899d078395fae525c5d8493a673e3f73568e))
* **tma:** load and evaluate EKCH volume ([#613](https://github.com/flightstrips/FlightStrips/issues/613)) ([785ab32](https://github.com/flightstrips/FlightStrips/commit/785ab321590e0f17a53c9feaf1d0f8a4b2ef906c))
* **tma:** persist arrival entry state ([#622](https://github.com/flightstrips/FlightStrips/issues/622)) ([e289d47](https://github.com/flightstrips/FlightStrips/commit/e289d47fae5236253906c8801354fc45a9d8a9bf))
* **tma:** publish AMAN freeze protection ([#669](https://github.com/flightstrips/FlightStrips/issues/669)) ([b4acf3c](https://github.com/flightstrips/FlightStrips/commit/b4acf3cd2ee4a94c300d762cc64a8e26ffabe1e8))


### Bug Fixes

* **aman:** consume explicit terminal path identities ([#628](https://github.com/flightstrips/FlightStrips/issues/628)) ([6ad3593](https://github.com/flightstrips/FlightStrips/commit/6ad35936aa1d26c03d3dfa93907b8695b8c314d0))
* **aman:** derive FMP authority from position ([#727](https://github.com/flightstrips/FlightStrips/issues/727)) ([7620a63](https://github.com/flightstrips/FlightStrips/commit/7620a63abcb89f67b96b8bb92291e0206b606a98))
* **aman:** recognize FMP on primed frequency ([#720](https://github.com/flightstrips/FlightStrips/issues/720)) ([9a1d601](https://github.com/flightstrips/FlightStrips/commit/9a1d6017729fbf9ae8dc840a4d68226a24e4a939))
* **aman:** stabilize reconciliation and gain-loss updates ([#726](https://github.com/flightstrips/FlightStrips/issues/726)) ([e9e0f12](https://github.com/flightstrips/FlightStrips/commit/e9e0f12fa5913ad23a933d7dd2518e3d1a3a32ab))
* **aman:** use replay clock across operational runtime ([#716](https://github.com/flightstrips/FlightStrips/issues/716)) ([2ac62a9](https://github.com/flightstrips/FlightStrips/commit/2ac62a9f66e4b4dc405dbbd574b9ed4914bbd7e7))
* filter each logging destination independently ([#718](https://github.com/flightstrips/FlightStrips/issues/718)) ([f1b0d5f](https://github.com/flightstrips/FlightStrips/commit/f1b0d5f8052e1b57191c2c7e7ab3a1111a6bb7fb))
* respect configured console log level ([#717](https://github.com/flightstrips/FlightStrips/issues/717)) ([2d04679](https://github.com/flightstrips/FlightStrips/commit/2d046793c44b64ae65b231df7477175dfce8fe97))
* **strip:** ignore remote arrival stand updates ([#722](https://github.com/flightstrips/FlightStrips/issues/722)) ([3df6f40](https://github.com/flightstrips/FlightStrips/commit/3df6f402191a268550e6c41bda5f106b661f58ed))

## [2.0.0](https://github.com/flightstrips/FlightStrips/compare/backend/v1.4.0...backend/v2.0.0) (2026-09-11)


### ⚠ BREAKING CHANGES

* **websocket:** EuroScope websocket clients must use the protobuf envelope protocol; JSON clients are no longer supported.

### Features

* **aman:** accept authenticated direct-to facts ([#575](https://github.com/flightstrips/FlightStrips/issues/575)) ([df4dde1](https://github.com/flightstrips/FlightStrips/commit/df4dde132eaa1da6b46630b15768bb7232227ca1))
* **aman:** add live go-around confirmation ([#602](https://github.com/flightstrips/FlightStrips/issues/602)) ([5193fb6](https://github.com/flightstrips/FlightStrips/commit/5193fb6314007fcb9f9906f8061d2e76705d7dc9))
* **aman:** add TMT traffic prediction ([#601](https://github.com/flightstrips/FlightStrips/issues/601)) ([f4b78a3](https://github.com/flightstrips/FlightStrips/commit/f4b78a3d2761c5d45fbd4774909c9bee38b52942))
* **aman:** stream gain-loss replacements to EuroScope ([#573](https://github.com/flightstrips/FlightStrips/issues/573)) ([f53cbf3](https://github.com/flightstrips/FlightStrips/commit/f53cbf3d776348aeef5791ee92d00e6851c5b44f))
* **websocket:** add bidirectional payload metrics ([#593](https://github.com/flightstrips/FlightStrips/issues/593)) ([cd879f0](https://github.com/flightstrips/FlightStrips/commit/cd879f0fb375d49cc0e51cfe55da41c42c95b701))
* **websocket:** replace JSON transport with protobuf ([#598](https://github.com/flightstrips/FlightStrips/issues/598)) ([2612c56](https://github.com/flightstrips/FlightStrips/commit/2612c5613ecb70f27fe37840eb859a02f36d523f))


### Bug Fixes

* align WTC/L sequencing with RETA policy ([#599](https://github.com/flightstrips/FlightStrips/issues/599)) ([844e1d6](https://github.com/flightstrips/FlightStrips/commit/844e1d62e295b25dd52dd69bd57f69a463d7d998))
* **aman:** enable server-authorized FMP controls ([#596](https://github.com/flightstrips/FlightStrips/issues/596)) ([dea967a](https://github.com/flightstrips/FlightStrips/commit/dea967a76058f504a92dbf30c75ea6bc3b4bf0a5))
* **aman:** keep late superstable aircraft locked ([#594](https://github.com/flightstrips/FlightStrips/issues/594)) ([0a42bde](https://github.com/flightstrips/FlightStrips/commit/0a42bde256c55b129fffc4284e0a2468733c88be))
* **aman:** promote flights into vacant slots ([#600](https://github.com/flightstrips/FlightStrips/issues/600)) ([6828b8b](https://github.com/flightstrips/FlightStrips/commit/6828b8b01b66d10b5f7ceac31796f7162518ee92))
* **aman:** separate runway selection from arrival rates ([#597](https://github.com/flightstrips/FlightStrips/issues/597)) ([d0d2a6b](https://github.com/flightstrips/FlightStrips/commit/d0d2a6b3a6465727ad1835c9593df393ac7af698))

## [1.4.0](https://github.com/flightstrips/FlightStrips/compare/backend/v1.3.3...backend/v1.4.0) (2026-09-09)


### Features

* **websocket:** measure outbound payload bytes ([#580](https://github.com/flightstrips/FlightStrips/issues/580)) ([c2ab8fa](https://github.com/flightstrips/FlightStrips/commit/c2ab8fa52af75cecd2c21b6ca7b859970b88e034))

## [1.3.3](https://github.com/flightstrips/FlightStrips/compare/backend/v1.3.2...backend/v1.3.3) (2026-09-09)


### Bug Fixes

* **observability:** use host CPU metrics in performance dashboard ([#571](https://github.com/flightstrips/FlightStrips/issues/571)) ([5ef1267](https://github.com/flightstrips/FlightStrips/commit/5ef1267a68fa79be6d9cb6a1b36d6125197fafcc))
* **strip:** reduce aircraft position database fan-out ([#577](https://github.com/flightstrips/FlightStrips/issues/577)) ([26d5ce4](https://github.com/flightstrips/FlightStrips/commit/26d5ce4391f18b54071355fb898e1ee3ed6400f8))

## [1.3.2](https://github.com/flightstrips/FlightStrips/compare/backend/v1.3.1...backend/v1.3.2) (2026-09-08)


### Bug Fixes

* support Docker secret file configuration ([#568](https://github.com/flightstrips/FlightStrips/issues/568)) ([85f280c](https://github.com/flightstrips/FlightStrips/commit/85f280c6766647f0c89b74515560cc385a9ac58d))

## [1.3.1](https://github.com/flightstrips/FlightStrips/compare/backend/v1.3.0...backend/v1.3.1) (2026-09-08)


### Bug Fixes

* **stand:** accept a pushback route sent as a string or a list ([#552](https://github.com/flightstrips/FlightStrips/issues/552)) ([0487824](https://github.com/flightstrips/FlightStrips/commit/0487824eacf4f6cdeab5c5440af5dc103781df8e))
* **stand:** clear stale EST occupancy blocks ([#550](https://github.com/flightstrips/FlightStrips/issues/550)) ([c0588f9](https://github.com/flightstrips/FlightStrips/commit/c0588f9ea8da92596f1752a3d7b68d727af116b3))

## [1.3.0](https://github.com/flightstrips/FlightStrips/compare/backend/v1.2.0...backend/v1.3.0) (2026-09-08)


### Features

* **stand:** infer the EKCH pushback points from the Simnord profile ([#548](https://github.com/flightstrips/FlightStrips/issues/548)) ([8df073f](https://github.com/flightstrips/FlightStrips/commit/8df073fac09a5f9d3a3d275e0a57b715ac5e7561))

## [1.2.0](https://github.com/flightstrips/FlightStrips/compare/backend/v1.1.1...backend/v1.2.0) (2026-09-08)


### Features

* **stand:** assign stands and pushback points to pilots through GSX ([#546](https://github.com/flightstrips/FlightStrips/issues/546)) ([a4539e9](https://github.com/flightstrips/FlightStrips/commit/a4539e903c0ae4d1794ec694f1cfe8e20c59af1e))

## [1.1.1](https://github.com/flightstrips/FlightStrips/compare/backend/v1.1.0...backend/v1.1.1) (2026-09-07)


### Bug Fixes

* **stand:** explain rejected manual assignments ([#539](https://github.com/flightstrips/FlightStrips/issues/539)) ([e970d9f](https://github.com/flightstrips/FlightStrips/commit/e970d9f86739ecab9e728981d02f10b985c2b4c3))
* **strip:** route mismatched runways and allow force assume ([#540](https://github.com/flightstrips/FlightStrips/issues/540)) ([ff3dd93](https://github.com/flightstrips/FlightStrips/commit/ff3dd933b4b29f4646ca13ee05b80153df728ea6))
* **strip:** serialize owner lists before persistence ([#537](https://github.com/flightstrips/FlightStrips/issues/537)) ([a69acf0](https://github.com/flightstrips/FlightStrips/commit/a69acf043fdfbb24a2fc838cdd2b5f202f10c4be))

## [1.1.0](https://github.com/flightstrips/FlightStrips/compare/backend/v1.0.5...backend/v1.1.0) (2026-09-06)


### Features

* add CPU attribution and work amplification telemetry ([#523](https://github.com/flightstrips/FlightStrips/issues/523)) ([87b019a](https://github.com/flightstrips/FlightStrips/commit/87b019ab2dde80669bddd1c4817d555679068e5f))


### Bug Fixes

* **session:** reuse transceiver route inputs ([#522](https://github.com/flightstrips/FlightStrips/issues/522)) ([7285d9d](https://github.com/flightstrips/FlightStrips/commit/7285d9df1e1247b46a6c08e464582b6fa54c6be0))
* **session:** stabilize EuroScope sync recovery ([#520](https://github.com/flightstrips/FlightStrips/issues/520)) ([60d54ab](https://github.com/flightstrips/FlightStrips/commit/60d54ab3532614c0c82736ae86384e9d5e1597c8))

## [1.0.5](https://github.com/flightstrips/FlightStrips/compare/backend/v1.0.4...backend/v1.0.5) (2026-09-05)


### Bug Fixes

* **stand:** preserve departure stand after vacating ([#515](https://github.com/flightstrips/FlightStrips/issues/515)) ([562e14a](https://github.com/flightstrips/FlightStrips/commit/562e14a5b47422ad9546093f0475f13e684d49a5))
* **strip:** coalesce master position updates ([#519](https://github.com/flightstrips/FlightStrips/issues/519)) ([ff32b3d](https://github.com/flightstrips/FlightStrips/commit/ff32b3dca523c7ab43549423387aa053e9317dd5))

## [1.0.4](https://github.com/flightstrips/FlightStrips/compare/backend/v1.0.3...backend/v1.0.4) (2026-09-05)


### Bug Fixes

* **strip:** preserve next-sector display during coordination ([#511](https://github.com/flightstrips/FlightStrips/issues/511)) ([3b284d4](https://github.com/flightstrips/FlightStrips/commit/3b284d4ee49724bfb177d2117f0f72e6d0e78b1f))
* **strip:** preserve tower-visible taxi bay ([#508](https://github.com/flightstrips/FlightStrips/issues/508)) ([fc6337c](https://github.com/flightstrips/FlightStrips/commit/fc6337cb389a1b9fa5a44efa6a5b93e00840d781))
* **strip:** resolve cross-coupled coordination targets ([#512](https://github.com/flightstrips/FlightStrips/issues/512)) ([82fe613](https://github.com/flightstrips/FlightStrips/commit/82fe613c393063df7c86ae7f814cfafe15746c1d))

## [1.0.3](https://github.com/flightstrips/FlightStrips/compare/backend/v1.0.2...backend/v1.0.3) (2026-09-04)


### Bug Fixes

* **clearance:** ignore own cross-coupled and observer positions ([#505](https://github.com/flightstrips/FlightStrips/issues/505)) ([bfd501b](https://github.com/flightstrips/FlightStrips/commit/bfd501b16b5f6a9cb33635f4ac6be46ad459f944))
* **strip:** limit sessions to operational EuroScope traffic ([#506](https://github.com/flightstrips/FlightStrips/issues/506)) ([9d44127](https://github.com/flightstrips/FlightStrips/commit/9d4412726c69d3d6435dee580ac3476030124bd8))
* **strip:** prevent position updates from reverting bay changes ([#502](https://github.com/flightstrips/FlightStrips/issues/502)) ([fa3954e](https://github.com/flightstrips/FlightStrips/commit/fa3954efc520aba551625d1354bb273ce0ad6b32))
* **strip:** reveal API prefiles on EuroScope position ([#504](https://github.com/flightstrips/FlightStrips/issues/504)) ([6bea654](https://github.com/flightstrips/FlightStrips/commit/6bea6540cbbfd54d9c285f1368fa6ecbb97aabcd))

## [1.0.2](https://github.com/flightstrips/FlightStrips/compare/backend/v1.0.1...backend/v1.0.2) (2026-09-04)


### Bug Fixes

* **stand:** Add RUK to stand assignment ([#500](https://github.com/flightstrips/FlightStrips/issues/500)) ([d95a550](https://github.com/flightstrips/FlightStrips/commit/d95a5509f709d5e12cc98b7a7bcad0f05c7f7459))

## [1.0.1](https://github.com/flightstrips/FlightStrips/compare/backend/v1.0.0...backend/v1.0.1) (2026-09-04)


### Bug Fixes

* **strip:** keep completed departures hidden ([#498](https://github.com/flightstrips/FlightStrips/issues/498)) ([9c03802](https://github.com/flightstrips/FlightStrips/commit/9c0380235ae05003db6e73001225a29ff3fa93fa))

## [1.0.0](https://github.com/flightstrips/FlightStrips/compare/backend/v0.47.0...backend/v1.0.0) (2026-09-03)


### ⚠ BREAKING CHANGES

* **cdm:** unify TOBT and sequencing authority ([#492](https://github.com/flightstrips/FlightStrips/issues/492))

### Features

* read TopSky holding clearances and carry them to the frontend ([#476](https://github.com/flightstrips/FlightStrips/issues/476)) ([95e3bbc](https://github.com/flightstrips/FlightStrips/commit/95e3bbce7a0881d937fbf0a511f1b0f28824f40e))
* **strip:** allow movement across workflow bays ([#487](https://github.com/flightstrips/FlightStrips/issues/487)) ([70aa133](https://github.com/flightstrips/FlightStrips/commit/70aa133837205c271378828c16084afb66b38c01))


### Bug Fixes

* **aman:** update EKCH terminal data for AIRAC 2609 ([#494](https://github.com/flightstrips/FlightStrips/issues/494)) ([c020050](https://github.com/flightstrips/FlightStrips/commit/c020050267ed1fcbbc44844088ea58f906e47478))
* **cdm:** unify TOBT and sequencing authority ([#492](https://github.com/flightstrips/FlightStrips/issues/492)) ([a001118](https://github.com/flightstrips/FlightStrips/commit/a0011189ddd6ccc88c2a50214a9d6ea3eac046e5))
* harden synchronization, validation, and strip state ([#496](https://github.com/flightstrips/FlightStrips/issues/496)) ([2cb1d00](https://github.com/flightstrips/FlightStrips/commit/2cb1d00dc7cbd8f6e52d56de4fcdef5f0ae0b637))
* **pdc:** generate squawks for revealed departures ([#484](https://github.com/flightstrips/FlightStrips/issues/484)) ([802e574](https://github.com/flightstrips/FlightStrips/commit/802e574643c6c7f51034cc0bac2dc916a495745a))
* **stand:** cap arrival reconciliation work ([#493](https://github.com/flightstrips/FlightStrips/issues/493)) ([7944f88](https://github.com/flightstrips/FlightStrips/commit/7944f88654e4478d0f38c626332e1a17b5b3e2e6))
* **stand:** improve monitoring timeline and recovery ([#479](https://github.com/flightstrips/FlightStrips/issues/479)) ([11d4e52](https://github.com/flightstrips/FlightStrips/commit/11d4e52fc1f5a1c12d3d1eedddc756d4e494dccb))
* **stand:** retain observed overlapping stands ([#489](https://github.com/flightstrips/FlightStrips/issues/489)) ([812681a](https://github.com/flightstrips/FlightStrips/commit/812681a0cb7666741d7e68715dc184bf6024d3b4))
* **stand:** stabilize lifecycle assignments ([#486](https://github.com/flightstrips/FlightStrips/issues/486)) ([56ec137](https://github.com/flightstrips/FlightStrips/commit/56ec137c933436cfe28685a94f9b7a9e5f8fe88d))
* **strip:** parse VATSIM transceiver coverage ([#488](https://github.com/flightstrips/FlightStrips/issues/488)) ([bf8436c](https://github.com/flightstrips/FlightStrips/commit/bf8436c74a70182abd1c507173dd9698c450a60e))
* **strip:** prioritize validation issues ([#495](https://github.com/flightstrips/FlightStrips/issues/495)) ([77e3441](https://github.com/flightstrips/FlightStrips/commit/77e34413eba684f46e4689cd81dbcc1ad32c7f6c))
* **strip:** restrict non-cleared bay transfers ([#490](https://github.com/flightstrips/FlightStrips/issues/490)) ([ebe490d](https://github.com/flightstrips/FlightStrips/commit/ebe490d59acc974fed5cd76c370fcfaaf1b25de8))

## [0.47.0](https://github.com/flightstrips/FlightStrips/compare/backend/v0.46.3...backend/v0.47.0) (2026-08-20)


### Features

* **stand:** update EKCH stand assignment configuration ([#472](https://github.com/flightstrips/FlightStrips/issues/472)) ([780587d](https://github.com/flightstrips/FlightStrips/commit/780587d6c469cfb584e3c15e904ec8e3850b6dc7))
* **strip:** assign cargo operators to EKCH stands ([#474](https://github.com/flightstrips/FlightStrips/issues/474)) ([decd68c](https://github.com/flightstrips/FlightStrips/commit/decd68ce650e9c1a4c3e0ace9b8fc22ff6c5f089))

## [0.46.3](https://github.com/flightstrips/FlightStrips/compare/backend/v0.46.2...backend/v0.46.3) (2026-08-11)


### Bug Fixes

* **stand:** prevent unsafe allocation overlaps ([#461](https://github.com/flightstrips/FlightStrips/issues/461)) ([7e9d514](https://github.com/flightstrips/FlightStrips/commit/7e9d514780a2a6abb7fc15d7a1b70fcd51c8bb76))

## [0.46.2](https://github.com/flightstrips/FlightStrips/compare/backend/v0.46.1...backend/v0.46.2) (2026-08-10)


### Bug Fixes

* **stand:** correct allocation lifecycle and timeline ([#460](https://github.com/flightstrips/FlightStrips/issues/460)) ([f025b07](https://github.com/flightstrips/FlightStrips/commit/f025b07ac35f797ffddc8452c70f8095120ed924))
* **strip:** explain departure route failures ([#458](https://github.com/flightstrips/FlightStrips/issues/458)) ([2deb95e](https://github.com/flightstrips/FlightStrips/commit/2deb95e22b315a32c2d576b9b3c3506056eb3a7b))

## [0.46.1](https://github.com/flightstrips/FlightStrips/compare/backend/v0.46.0...backend/v0.46.1) (2026-08-10)


### Bug Fixes

* **sat:** remove ambiguous ITY LIMC assignment ([#456](https://github.com/flightstrips/FlightStrips/issues/456)) ([5c734e3](https://github.com/flightstrips/FlightStrips/commit/5c734e34e7f099212d8676dcace535a25e45e884))

## [0.46.0](https://github.com/flightstrips/FlightStrips/compare/backend/v0.45.0...backend/v0.46.0) (2026-08-09)


### Features

* **aman:** improve arrival prediction and replay diagnostics ([#450](https://github.com/flightstrips/FlightStrips/issues/450)) ([7c11856](https://github.com/flightstrips/FlightStrips/commit/7c118568b9eaad9318978b65053b8f38c52a71e3))


### Bug Fixes

* **aman:** update EKCH terminal data for AIRAC 2608 ([#452](https://github.com/flightstrips/FlightStrips/issues/452)) ([a6f9fff](https://github.com/flightstrips/FlightStrips/commit/a6f9fff9f28d2f3e390ce9b3f20238363fb35d4b))
* **stand:** stabilize arrival assignment lifecycle ([#454](https://github.com/flightstrips/FlightStrips/issues/454)) ([ab1fcd4](https://github.com/flightstrips/FlightStrips/commit/ab1fcd443aeeb654a1ec5d283669cd7156e210a9))

## [0.45.0](https://github.com/flightstrips/FlightStrips/compare/backend/v0.44.1...backend/v0.45.0) (2026-07-27)


### Features

* **cdm:** display active departure rates ([#445](https://github.com/flightstrips/FlightStrips/issues/445)) ([5c873e4](https://github.com/flightstrips/FlightStrips/commit/5c873e4ffc873650f55109db21b926f39c964f3a))

## [0.44.1](https://github.com/flightstrips/FlightStrips/compare/backend/v0.44.0...backend/v0.44.1) (2026-07-27)


### Bug Fixes

* **squawk:** retry pending squawk generation ([#442](https://github.com/flightstrips/FlightStrips/issues/442)) ([d0d9ab8](https://github.com/flightstrips/FlightStrips/commit/d0d9ab885addf5d023f68d70af211c846497de9f))
* stabilize arrival stand assignments ([#444](https://github.com/flightstrips/FlightStrips/issues/444)) ([b7ec57f](https://github.com/flightstrips/FlightStrips/commit/b7ec57fd32d3cc4521b7299b55e105a6c02f61d4))

## [0.44.0](https://github.com/flightstrips/FlightStrips/compare/backend/v0.43.0...backend/v0.44.0) (2026-07-25)


### Features

* **stand:** show live EFB stand availability ([#438](https://github.com/flightstrips/FlightStrips/issues/438)) ([f5f494a](https://github.com/flightstrips/FlightStrips/commit/f5f494adf2e9f6f10d7544039ff95d8c2f32d116))


### Bug Fixes

* **strip:** generate squawks for VATSIM logons ([#440](https://github.com/flightstrips/FlightStrips/issues/440)) ([1057cd5](https://github.com/flightstrips/FlightStrips/commit/1057cd555d7c0b3c2dfa0b385018e474a4a448f8))
* **strip:** remove no-stand validation ([#441](https://github.com/flightstrips/FlightStrips/issues/441)) ([e85895c](https://github.com/flightstrips/FlightStrips/commit/e85895cdc7af86588583cd57c9a00212b0e66d34))

## [0.43.0](https://github.com/flightstrips/FlightStrips/compare/backend/v0.42.2...backend/v0.43.0) (2026-07-25)


### Features

* **navigation:** decouple source from aman ([#436](https://github.com/flightstrips/FlightStrips/issues/436)) ([2852849](https://github.com/flightstrips/FlightStrips/commit/2852849cae54c74c76a83341cea239a682cbdb36))
* **sat:** improve stand assignment status ([#437](https://github.com/flightstrips/FlightStrips/issues/437)) ([eb62850](https://github.com/flightstrips/FlightStrips/commit/eb628503f56efdd0600aa88af6e8ab4b1870fc39))

## [0.42.2](https://github.com/flightstrips/FlightStrips/compare/backend/v0.42.1...backend/v0.42.2) (2026-07-24)


### Bug Fixes

* **stand:** target EuroScope stand updates ([#431](https://github.com/flightstrips/FlightStrips/issues/431)) ([f6a6618](https://github.com/flightstrips/FlightStrips/commit/f6a6618467d748160dddc8418aa1de482c017539))

## [0.42.1](https://github.com/flightstrips/FlightStrips/compare/backend/v0.42.0...backend/v0.42.1) (2026-07-24)


### Bug Fixes

* **cdm:** clamp invalid EOBT before sequencing ([#429](https://github.com/flightstrips/FlightStrips/issues/429)) ([c5ae002](https://github.com/flightstrips/FlightStrips/commit/c5ae002f5641f40e83e81e4d36f7554232f73532))

## [0.42.0](https://github.com/flightstrips/FlightStrips/compare/backend/v0.41.0...backend/v0.42.0) (2026-07-24)


### Features

* add opt-in pprof diagnostics ([#427](https://github.com/flightstrips/FlightStrips/issues/427)) ([07c4b77](https://github.com/flightstrips/FlightStrips/commit/07c4b774cc30cd28ce8d5e6255525b15c0e01322))

## [0.41.0](https://github.com/flightstrips/FlightStrips/compare/backend/v0.40.0...backend/v0.41.0) (2026-07-24)


### Features

* **aman:** add authorized action handlers ([#417](https://github.com/flightstrips/FlightStrips/issues/417)) ([17a82ec](https://github.com/flightstrips/FlightStrips/commit/17a82ecc81faf9422902c02db40437c6c2f905c8))
* **aman:** add initial TETA review workflow ([#411](https://github.com/flightstrips/FlightStrips/issues/411)) ([41af176](https://github.com/flightstrips/FlightStrips/commit/41af1761d873abdf22a880cec60015b6e6988877))
* **aman:** apply sequence policy commands ([#413](https://github.com/flightstrips/FlightStrips/issues/413)) ([37ef9a5](https://github.com/flightstrips/FlightStrips/commit/37ef9a521693bdc41806f04b81aac297520fa683))
* **aman:** coordinate sequence state commits ([#414](https://github.com/flightstrips/FlightStrips/issues/414)) ([c2c2b64](https://github.com/flightstrips/FlightStrips/commit/c2c2b6463d0cf4f683066ea0c7d06ae64fdd9dd7))
* **aman:** define frontend state contract ([#416](https://github.com/flightstrips/FlightStrips/issues/416)) ([a3347ee](https://github.com/flightstrips/FlightStrips/commit/a3347eec0b1fcef6f6f3820a8171d5a5535862ff))
* **aman:** detect and report go-arounds ([#409](https://github.com/flightstrips/FlightStrips/issues/409)) ([d4cc011](https://github.com/flightstrips/FlightStrips/commit/d4cc011619f13dccf3d4d96408ed602eadbf2fe8))
* **aman:** generate deterministic runway slots ([#412](https://github.com/flightstrips/FlightStrips/issues/412)) ([9b4d43b](https://github.com/flightstrips/FlightStrips/commit/9b4d43b9ddc9e2be9b7c6b8697fd3270264571e9))
* **aman:** handle sudden and disconnected traffic ([#410](https://github.com/flightstrips/FlightStrips/issues/410)) ([49a10da](https://github.com/flightstrips/FlightStrips/commit/49a10daa859d91e578904807f425578fa2216935))
* **aman:** implement CPH calculation and STAR spacing ([#421](https://github.com/flightstrips/FlightStrips/issues/421)) ([81e7c5c](https://github.com/flightstrips/FlightStrips/commit/81e7c5c414a1f8d74d1f1b15e373ce96ad0e1a1b))
* **aman:** implement flight lifecycle state machine ([#408](https://github.com/flightstrips/FlightStrips/issues/408)) ([897888d](https://github.com/flightstrips/FlightStrips/commit/897888dbfe63bf9a62ec0a13ea382fa398fd2ca8))
* **aman:** smooth operational arrival predictions ([#405](https://github.com/flightstrips/FlightStrips/issues/405)) ([75d9f14](https://github.com/flightstrips/FlightStrips/commit/75d9f142951bfc30c686aa6da41baab9367b2a48))
* **efb:** show published arrival data ([#426](https://github.com/flightstrips/FlightStrips/issues/426)) ([b4e0575](https://github.com/flightstrips/FlightStrips/commit/b4e05755eea3cc8c5709861ba207e5adb3309d94))


### Bug Fixes

* **aman:** Improvements to AMAN and details page ([#424](https://github.com/flightstrips/FlightStrips/issues/424)) ([df97932](https://github.com/flightstrips/FlightStrips/commit/df97932514b2baebfad7c02ddc43b401dccb3c5d))
* **stand:** respect arrival reservation windows ([#420](https://github.com/flightstrips/FlightStrips/issues/420)) ([0ab3dc3](https://github.com/flightstrips/FlightStrips/commit/0ab3dc3d60e7e57fdb9a5a4bedc6dcdd061b7f06))

## [0.40.0](https://github.com/flightstrips/FlightStrips/compare/backend/v0.39.0...backend/v0.40.0) (2026-07-22)


### Features

* **aman:** activate navigation datasets safely ([#374](https://github.com/flightstrips/FlightStrips/issues/374)) ([30fdff3](https://github.com/flightstrips/FlightStrips/commit/30fdff30cc819bd724564d20342f0c78ffb27b56))
* **aman:** add baseline arrival estimates ([#376](https://github.com/flightstrips/FlightStrips/issues/376)) ([5f8efa9](https://github.com/flightstrips/FlightStrips/commit/5f8efa935520a5a9c5d80cb6fe30eb2253ae84c7))
* **aman:** add deterministic replay harness ([#399](https://github.com/flightstrips/FlightStrips/issues/399)) ([ce74741](https://github.com/flightstrips/FlightStrips/commit/ce747417a179f4cf649e3b3ffdada8c040d0ee85))
* **aman:** add performance and wind correction ([#378](https://github.com/flightstrips/FlightStrips/issues/378)) ([ddd3d0e](https://github.com/flightstrips/FlightStrips/commit/ddd3d0e9cbc86c5bce224a0f17847339b85406ab))
* **aman:** add technical health and observability ([#398](https://github.com/flightstrips/FlightStrips/issues/398)) ([ece43d3](https://github.com/flightstrips/FlightStrips/commit/ece43d315f6a40cf77782e3b3b400fd62795a01c))
* **aman:** add validation reports ([#400](https://github.com/flightstrips/FlightStrips/issues/400)) ([324579d](https://github.com/flightstrips/FlightStrips/commit/324579d0d521b137d442fa5ee5af10a9b71f2f1d))
* **aman:** calculate route trajectory and DTG ([#377](https://github.com/flightstrips/FlightStrips/issues/377)) ([afa5074](https://github.com/flightstrips/FlightStrips/commit/afa5074438353da7b304ffb991a7ced76a782f9b))
* **aman:** define navigation contracts ([#370](https://github.com/flightstrips/FlightStrips/issues/370)) ([b5a43f5](https://github.com/flightstrips/FlightStrips/commit/b5a43f563cb5da4b7e48ed8636947373f984667e))
* **aman:** enforce rollout gates ([#401](https://github.com/flightstrips/FlightStrips/issues/401)) ([ce20080](https://github.com/flightstrips/FlightStrips/commit/ce200804794b1656d348d1847964dc3f3766e01b))
* **aman:** implement AIRAC.NET navigation adapter ([#373](https://github.com/flightstrips/FlightStrips/issues/373)) ([66196d3](https://github.com/flightstrips/FlightStrips/commit/66196d31f26240044f25d816ced4b8ffc0cdb349))
* **aman:** persist navigation cache ([#371](https://github.com/flightstrips/FlightStrips/issues/371)) ([d572174](https://github.com/flightstrips/FlightStrips/commit/d5721744993667b82d762ea18dd0536e360d6168))
* **aman:** publish VATSIM observations ([#369](https://github.com/flightstrips/FlightStrips/issues/369)) ([c1f5479](https://github.com/flightstrips/FlightStrips/commit/c1f547935c2f778eb4d51d0fa05c5e85701d7b59))
* **efb:** add contextual departure briefing and handover ([#403](https://github.com/flightstrips/FlightStrips/issues/403)) ([8adb8ab](https://github.com/flightstrips/FlightStrips/commit/8adb8ab3a202ae194c0a9b409110b12fe7f19af6))
* **strip:** add tactical strip ownership ([#395](https://github.com/flightstrips/FlightStrips/issues/395)) ([dbe1784](https://github.com/flightstrips/FlightStrips/commit/dbe178412e7eb3f9b9b3d12aa9c8ec4c0689289c))


### Bug Fixes

* **strip:** improve EST transfer robustness ([#402](https://github.com/flightstrips/FlightStrips/issues/402)) ([368f431](https://github.com/flightstrips/FlightStrips/commit/368f43118c61b5c9e8005a703168c83dfaa7bb6f))

## [0.39.0](https://github.com/flightstrips/FlightStrips/compare/backend/v0.38.0...backend/v0.39.0) (2026-07-20)


### Features

* **aman:** configure runtime modes ([#367](https://github.com/flightstrips/FlightStrips/issues/367)) ([93a69c2](https://github.com/flightstrips/FlightStrips/commit/93a69c2d491dddd70bd8de3338624126ec545d41))
* **aman:** define shared domain contracts ([#366](https://github.com/flightstrips/FlightStrips/issues/366)) ([1518adb](https://github.com/flightstrips/FlightStrips/commit/1518adbbf89f3841223aa8023814fc7d11cfb8a9))
* **aman:** persist operational state ([#368](https://github.com/flightstrips/FlightStrips/issues/368)) ([135deb1](https://github.com/flightstrips/FlightStrips/commit/135deb1c1b24d1e198f1e9067a0ead85eaed9da9))
* **handover:** resolve EKCH transfers from radio coverage ([#386](https://github.com/flightstrips/FlightStrips/issues/386)) ([6dccd12](https://github.com/flightstrips/FlightStrips/commit/6dccd12d857e9d0b86da4ff9947c62e09fea8933))

## [0.38.0](https://github.com/flightstrips/FlightStrips/compare/backend/v0.37.0...backend/v0.38.0) (2026-07-18)


### Features

* Add feature flag for ES private messages ([beb99b8](https://github.com/flightstrips/FlightStrips/commit/beb99b8cd23fe4f518b627b98202014407ffc16c))


### Bug Fixes

* allow aircraft already spawned to keep their stand ([2c5e6f0](https://github.com/flightstrips/FlightStrips/commit/2c5e6f0afca46032f4dc67123cacaab62185a191))
* **stand:** preserve assignments during stand conflicts ([14d4f42](https://github.com/flightstrips/FlightStrips/commit/14d4f425d831b4cbf041e5827e0176664fc5fc18))

## [0.37.0](https://github.com/flightstrips/FlightStrips/compare/backend/v0.36.0...backend/v0.37.0) (2026-07-18)


### Features

* add authenticated EFB behind feature flag ([#348](https://github.com/flightstrips/FlightStrips/issues/348)) ([b9fb84e](https://github.com/flightstrips/FlightStrips/commit/b9fb84ea9522a26cc9090468713568bef5be5c30))
* **sat:** add local test console ([#361](https://github.com/flightstrips/FlightStrips/issues/361)) ([782afae](https://github.com/flightstrips/FlightStrips/commit/782afae462081ddce1c2a32d5da07ee6e8c66c1e))
* send stand assignment ([#364](https://github.com/flightstrips/FlightStrips/issues/364)) ([ca957f2](https://github.com/flightstrips/FlightStrips/commit/ca957f2288e17ecceeeb45107f3348b255a10a44))
* **stand:** add system status diagnostics ([#358](https://github.com/flightstrips/FlightStrips/issues/358)) ([8f926b3](https://github.com/flightstrips/FlightStrips/commit/8f926b35f762968a5906d8dd9abaa46943698f28))
* **strip:** show arrival STAR in EFB ([#353](https://github.com/flightstrips/FlightStrips/issues/353)) ([d2431cb](https://github.com/flightstrips/FlightStrips/commit/d2431cb37783691d35fc9d632586bf2f82361583))
* **strip:** store arrival STAR ([#347](https://github.com/flightstrips/FlightStrips/issues/347)) ([02747f2](https://github.com/flightstrips/FlightStrips/commit/02747f28c25f9fd5e83655392164fdcbc49c5388))


### Bug Fixes

* **cdm:** align EST startup states ([#354](https://github.com/flightstrips/FlightStrips/issues/354)) ([3567888](https://github.com/flightstrips/FlightStrips/commit/3567888699c5134c393a8b53ea82395f2b10ab59))
* **cdm:** preserve TSAT after startup ([#345](https://github.com/flightstrips/FlightStrips/issues/345)) ([bf95c40](https://github.com/flightstrips/FlightStrips/commit/bf95c40a52939d2ed5a94dd2e7efe08f1e84d87d))
* **cdm:** restore EOBT clamping during strip sync ([#346](https://github.com/flightstrips/FlightStrips/issues/346)) ([547749e](https://github.com/flightstrips/FlightStrips/commit/547749e45526616fbe31b32de1e33c48c5042747))
* **cdm:** synchronize startup request timing ([#355](https://github.com/flightstrips/FlightStrips/issues/355)) ([53db077](https://github.com/flightstrips/FlightStrips/commit/53db07714180cd5afae83e21dc77f55e39f36674))
* **pdc:** allow Web PDC without Hoppie ([#359](https://github.com/flightstrips/FlightStrips/issues/359)) ([886e502](https://github.com/flightstrips/FlightStrips/commit/886e50245c601039a3651395a893ebe3b3e7cb67))
* **pdc:** clear pending state on EuroScope clearance ([#351](https://github.com/flightstrips/FlightStrips/issues/351)) ([28e6e78](https://github.com/flightstrips/FlightStrips/commit/28e6e78a9fbc95c31a0fad771bf3dd60aa0f470e))
* **sat:** complete airline stand assignment rules ([#360](https://github.com/flightstrips/FlightStrips/issues/360)) ([0f61b1c](https://github.com/flightstrips/FlightStrips/commit/0f61b1c06753c313b7a4df42d2062cee94f9c9b6))
* stand allocation blocks and retries ([#363](https://github.com/flightstrips/FlightStrips/issues/363)) ([03afd4c](https://github.com/flightstrips/FlightStrips/commit/03afd4c10adb0c4d20bea4fbdcc77e80cfc89d64))
* **stand:** synchronize lifecycle removals and adjacency ([#340](https://github.com/flightstrips/FlightStrips/issues/340)) ([eed49fb](https://github.com/flightstrips/FlightStrips/commit/eed49fb998d0543c3e2a7c7b272043bf3a4d8e26))
* Test console provide correct snapshot time ([#362](https://github.com/flightstrips/FlightStrips/issues/362)) ([6e253b9](https://github.com/flightstrips/FlightStrips/commit/6e253b9d25e522a9ec98dd07a685587732152d44))
* **websocket:** normalize EuroScope disconnect logs ([#349](https://github.com/flightstrips/FlightStrips/issues/349)) ([ecd1959](https://github.com/flightstrips/FlightStrips/commit/ecd19592abacd980189a4381ac7e44f409c30f4c))

## [0.36.0](https://github.com/flightstrips/FlightStrips/compare/backend/v0.35.1...backend/v0.36.0) (2026-07-12)


### Features

* **sat:** add validated airline assignment schema ([#275](https://github.com/flightstrips/FlightStrips/issues/275)) ([be3f7c6](https://github.com/flightstrips/FlightStrips/commit/be3f7c6e3390be342cc46073765d812fa0bc8bf2))
* **sat:** import aircraft reference data ([#270](https://github.com/flightstrips/FlightStrips/issues/270)) ([2e9bdb6](https://github.com/flightstrips/FlightStrips/commit/2e9bdb669d8a9e81f1b25bdc96d303fb64c33d9b))
* **sat:** import stand capability data ([#272](https://github.com/flightstrips/FlightStrips/issues/272)) ([8cc10ea](https://github.com/flightstrips/FlightStrips/commit/8cc10ea93a5ec0ef71889a982dc3fd0cea572971))
* **sat:** persist stand assignments and blocks ([#274](https://github.com/flightstrips/FlightStrips/issues/274)) ([8088d5b](https://github.com/flightstrips/FlightStrips/commit/8088d5bf1d5dff3a17f76a9f4f31c855ef3b1376))
* **stand:** add observability and replay ([#290](https://github.com/flightstrips/FlightStrips/issues/290)) ([22248f7](https://github.com/flightstrips/FlightStrips/commit/22248f70eb32acc8e295c043d7b1102b88b03080))
* **stand:** add strip assignment workflow ([#289](https://github.com/flightstrips/FlightStrips/issues/289)) ([376ee54](https://github.com/flightstrips/FlightStrips/commit/376ee545f30aa92e5c548a579bcbb2717db10cd6))
* **stand:** allocate stands transactionally ([#282](https://github.com/flightstrips/FlightStrips/issues/282)) ([d08eb51](https://github.com/flightstrips/FlightStrips/commit/d08eb516ae522700ab2e740f4f43974339e6c213))
* **stand:** calculate arrival ETA ([#283](https://github.com/flightstrips/FlightStrips/issues/283)) ([b34e6c9](https://github.com/flightstrips/FlightStrips/commit/b34e6c9f26fe8c93a0b54f1cb530de31397338e4))
* **stand:** complete SAT controller integration ([#287](https://github.com/flightstrips/FlightStrips/issues/287)) ([f35bcca](https://github.com/flightstrips/FlightStrips/commit/f35bcca32dc4bcfa4b78193d47bd42b5b7d4e777))
* **stand:** evaluate physical compatibility ([#277](https://github.com/flightstrips/FlightStrips/issues/277)) ([d3a2ed0](https://github.com/flightstrips/FlightStrips/commit/d3a2ed0c4d86839243036ba3d1a1f9ad54bd5696))
* **stand:** handle wrong stand departures ([#288](https://github.com/flightstrips/FlightStrips/issues/288)) ([b9024e7](https://github.com/flightstrips/FlightStrips/commit/b9024e78a33c2e4c440eb26068e5c2c05afe08c3))
* **stand:** implement arrival stage lifecycle ([#285](https://github.com/flightstrips/FlightStrips/issues/285)) ([3313fa1](https://github.com/flightstrips/FlightStrips/commit/3313fa12239160707262c29e07bfd34280c041b1))
* **stand:** implement departure reservation lifecycle ([#284](https://github.com/flightstrips/FlightStrips/issues/284)) ([05ddd6c](https://github.com/flightstrips/FlightStrips/commit/05ddd6cd7d750adf3ffe85667c8aa2ff98951721))
* **stand:** integrate EST board with SAT backend assignment and block metadata ([#286](https://github.com/flightstrips/FlightStrips/issues/286)) ([d37e8a9](https://github.com/flightstrips/FlightStrips/commit/d37e8a9445c8ad09b98aca5c2e411f92e5830147))
* **stand:** resolve flight compatibility facts ([#276](https://github.com/flightstrips/FlightStrips/issues/276)) ([fd85b0c](https://github.com/flightstrips/FlightStrips/commit/fd85b0c123027ac152eb763f359d6041bb06d7b2))
* **stand:** select weighted assignment tiers ([#280](https://github.com/flightstrips/FlightStrips/issues/280)) ([1022577](https://github.com/flightstrips/FlightStrips/commit/10225776f9f622cadb1526c90f2d2ca6db08adde))
* **vatsim:** expand feed cache snapshots ([#278](https://github.com/flightstrips/FlightStrips/issues/278)) ([dda9655](https://github.com/flightstrips/FlightStrips/commit/dda96558f1a711ee64c277db57edf38965f5e3a0))
* **vatsim:** reconcile flights into sessions ([#281](https://github.com/flightstrips/FlightStrips/issues/281)) ([5287dac](https://github.com/flightstrips/FlightStrips/commit/5287dac340c466b5090c2f9a0da4cffb6ff1bcd6))


### Bug Fixes

* **cdm:** initialize new sessions as master ([#291](https://github.com/flightstrips/FlightStrips/issues/291)) ([8eb06e0](https://github.com/flightstrips/FlightStrips/commit/8eb06e02d85e229d8ea5c7eb04f180d7c15c9f6c))
* **cdm:** prioritize confirmed TOBT flights ([#268](https://github.com/flightstrips/FlightStrips/issues/268)) ([d0cba64](https://github.com/flightstrips/FlightStrips/commit/d0cba64e676f3262e74195056bad342e5c239c8b))
* **cdm:** restrict sequencing to EuroScope flights ([#292](https://github.com/flightstrips/FlightStrips/issues/292)) ([fd10ea6](https://github.com/flightstrips/FlightStrips/commit/fd10ea646e7799eead6b2aa9f3ac057ea8af8383))
* **cdm:** stabilize midnight sequence recalculation test ([#279](https://github.com/flightstrips/FlightStrips/issues/279)) ([95cf074](https://github.com/flightstrips/FlightStrips/commit/95cf074c5dae1e0100b9705d1e58f6dd15636ae9))
* **stand:** hide offline departures from CLX ([#294](https://github.com/flightstrips/FlightStrips/issues/294)) ([13b7d83](https://github.com/flightstrips/FlightStrips/commit/13b7d83f1a777402b97a2262aac27b58fce7d970))
* **stand:** keep VATSIM-only departures hidden ([#295](https://github.com/flightstrips/FlightStrips/issues/295)) ([66f4dc7](https://github.com/flightstrips/FlightStrips/commit/66f4dc7f2181f287d30eed621069da1980801d15))
* **stand:** normalize VATSIM aircraft types ([#296](https://github.com/flightstrips/FlightStrips/issues/296)) ([7b57f4b](https://github.com/flightstrips/FlightStrips/commit/7b57f4bf3ff27dfaa2a045f4c0e604b091c83fea))
* **stand:** occupy stands for local aircraft ([#293](https://github.com/flightstrips/FlightStrips/issues/293)) ([b0b633c](https://github.com/flightstrips/FlightStrips/commit/b0b633cf45815adf138aad357a393f0ffaedc3af))

## [0.35.1](https://github.com/flightstrips/FlightStrips/compare/backend/v0.35.0...backend/v0.35.1) (2026-07-08)


### Bug Fixes

* **pdc:** sync web clearance state with strips ([#263](https://github.com/flightstrips/FlightStrips/issues/263)) ([020abac](https://github.com/flightstrips/FlightStrips/commit/020abac9370591881892740243ee4d2e5bd0966d))

## [0.35.0](https://github.com/flightstrips/FlightStrips/compare/backend/v0.34.0...backend/v0.35.0) (2026-07-07)


### Features

* add PrivateMessageSender and send_private_message event relay ([1ae21c7](https://github.com/flightstrips/FlightStrips/commit/1ae21c75ecc6a4e7f03a7ab70bcbd386e2e48a78)), closes [#221](https://github.com/flightstrips/FlightStrips/issues/221)
* **callsigns:** source spoken callsigns from the Euroscope plugin ([#234](https://github.com/flightstrips/FlightStrips/issues/234)) ([5354294](https://github.com/flightstrips/FlightStrips/commit/5354294c0afa48fb53174120a457bd49783680b5))
* **cdm:** enable CDM master by default for new sessions ([6f04f2a](https://github.com/flightstrips/FlightStrips/commit/6f04f2ab13a4ca0743f83835b804844a3a07e174))
* **CDM:** use CDM slot label for CTOT display ([#233](https://github.com/flightstrips/FlightStrips/issues/233)) ([8070a97](https://github.com/flightstrips/FlightStrips/commit/8070a97f08851a6e233dbb0428463e9289e7d968))
* Confirm voice clearance on cleared PDC moves ([#240](https://github.com/flightstrips/FlightStrips/issues/240)) ([6fdd6e8](https://github.com/flightstrips/FlightStrips/commit/6fdd6e8ebdd49c3223c75094e73c75b73f9731ad))
* **ecfmp:** add ECFMP API client, models, and restriction matcher ([6484810](https://github.com/flightstrips/FlightStrips/commit/6484810c27698f658bbfd07efcfc418aad1cdd41)), closes [#221](https://github.com/flightstrips/FlightStrips/issues/221)
* **ecfmp:** add test endpoints ([47cd871](https://github.com/flightstrips/FlightStrips/commit/47cd8715493272455eb5dd8058078e0c63e5c676))
* **ecfmp:** integrate ECFMP restrictions into CDM data model and events ([3f6ad7e](https://github.com/flightstrips/FlightStrips/commit/3f6ad7e544d60781dea0c7e3f9d3013aa1f644c4)), closes [#221](https://github.com/flightstrips/FlightStrips/issues/221)
* **es-plugin:** add ECFMP restriction fields to CdmState and tag items ([5ffe133](https://github.com/flightstrips/FlightStrips/commit/5ffe133c950c08776b2ccc88d11f31cfd0d2faf8)), closes [#221](https://github.com/flightstrips/FlightStrips/issues/221)
* **pdc:** enable mandatory route clearance flow permanently ([81319f9](https://github.com/flightstrips/FlightStrips/commit/81319f9da0b0681094b308b06f71c9dce9b85b9b))
* **pdc:** implement mandatory route clearance flow behind feature flag ([a829e39](https://github.com/flightstrips/FlightStrips/commit/a829e39cc356eaa12d5bba09fd6634389667cb9b))
* **pdc:** reject clearance with no SID or vectors ([1873260](https://github.com/flightstrips/FlightStrips/commit/18732606713d03c2d590f7c273c72a6e69541528))
* **pilot:** Expand pilot flight details ([cf4c5c8](https://github.com/flightstrips/FlightStrips/commit/cf4c5c8e2b56ea7c5fa2b31dce7db8431d6ebd88))


### Bug Fixes

* **backend:** reduce controller offline grace period from 60s to 15s ([#232](https://github.com/flightstrips/FlightStrips/issues/232)) ([3c0f4ee](https://github.com/flightstrips/FlightStrips/commit/3c0f4ee582deeb287382369f08c9847e679e70c8))
* **ecfmp:** clear mandatory route restriction after strip is cleared ([#256](https://github.com/flightstrips/FlightStrips/issues/256)) ([0b0ae65](https://github.com/flightstrips/FlightStrips/commit/0b0ae65c2d62673c44d66a643c6ae9301638f339))
* **ecfmp:** resolve critical bugs in ECFMP restriction implementation ([9fd6a3e](https://github.com/flightstrips/FlightStrips/commit/9fd6a3e69c84913ab8d9bbf08fe978d58d6dc3fd)), closes [#221](https://github.com/flightstrips/FlightStrips/issues/221)
* **pdc:** use departure atis and omit missing atis letter ([#231](https://github.com/flightstrips/FlightStrips/issues/231)) ([c067286](https://github.com/flightstrips/FlightStrips/commit/c0672867f7aa6b1da2477f4304a06fa4dac4beab))

## [0.34.0](https://github.com/flightstrips/FlightStrips/compare/backend/v0.33.0...backend/v0.34.0) (2026-05-25)


### Features

* **frontend,backend:** highlight manual TOBT times ([04cabb1](https://github.com/flightstrips/FlightStrips/commit/04cabb1cd0b3de4d3a8002261e22b71684b17ff9)), closes [#201](https://github.com/flightstrips/FlightStrips/issues/201)


### Bug Fixes

* **backend:** export Go runtime telemetry metrics ([aec5adf](https://github.com/flightstrips/FlightStrips/commit/aec5adf2b7536baf61b54a212601da0db2117e8f))
* **backend:** force online orchestration on ES reconnect ([44d3c55](https://github.com/flightstrips/FlightStrips/commit/44d3c55ecd998c720cd7c116ac0e473db5a7e294))
* **backend:** remove PDC EOBT validation gate ([e27220b](https://github.com/flightstrips/FlightStrips/commit/e27220b06a93d96962eec2519c20eade42f15b7c))
* **backend:** use covered frequencies for PDC departure ([a39a239](https://github.com/flightstrips/FlightStrips/commit/a39a2390da533639f4346fbd6484f86c9d8cc44a))
* **cdm:** batch websocket updates and cap backend memory ([76239a5](https://github.com/flightstrips/FlightStrips/commit/76239a536c8044f039bc2b1e9d388751a4bd3deb))

## [0.33.0](https://github.com/flightstrips/FlightStrips/compare/backend/v0.32.0...backend/v0.33.0) (2026-05-17)


### Features

* **acdm:** CDM improvements ([2f857fa](https://github.com/flightstrips/FlightStrips/commit/2f857fac7ef297c155023432c5ec366ed844f496))
* **controlzone:** add CONTROLZONE strip workflow ([49ac51c](https://github.com/flightstrips/FlightStrips/commit/49ac51cb24a0b8e2ab0c78dc68a6f38478067780))

## [0.32.0](https://github.com/flightstrips/FlightStrips/compare/backend/v0.31.0...backend/v0.32.0) (2026-05-16)


### Features

* **backend,frontend,plugin:** track client versions ([7c6d509](https://github.com/flightstrips/FlightStrips/commit/7c6d509aac88cb49980bd3fb54fa61ec5e559c5a))


### Bug Fixes

* **backend,plugin:** log websocket close reasons ([7e70d44](https://github.com/flightstrips/FlightStrips/commit/7e70d44435f6dcb4de1bc6e4b49af6b4e5d399d9))
* **backend:** serialize session recalculations ([18a34ad](https://github.com/flightstrips/FlightStrips/commit/18a34adaba4bc52c032d57a6f9f97ef5b8bff24f))

## [0.31.0](https://github.com/flightstrips/FlightStrips/compare/backend/v0.30.1...backend/v0.31.0) (2026-05-15)


### Features

* **vacs:** use controller LAN IP for associated frontends ([d1a32b0](https://github.com/flightstrips/FlightStrips/commit/d1a32b0223f4e589774b63982e502e418034d03a))


### Bug Fixes

* **backend:** align EKCH airborne layouts with ground coverage ([12748d2](https://github.com/flightstrips/FlightStrips/commit/12748d204211c91a5bb0bcd7c8b385e300683f69))

## [0.30.1](https://github.com/flightstrips/FlightStrips/compare/backend/v0.30.0...backend/v0.30.1) (2026-05-12)


### Bug Fixes

* keep arrivals out of departure bays ([4b26c7b](https://github.com/flightstrips/FlightStrips/commit/4b26c7b59a40f54859409c8a074e0c4f9576a70a))
* recalculate sectors after controller login ([1763692](https://github.com/flightstrips/FlightStrips/commit/176369212b42b1d774ab3adb2a25b71238eb25c1))

## [0.30.0](https://github.com/flightstrips/FlightStrips/compare/backend/v0.29.2...backend/v0.30.0) (2026-05-12)


### Features

* **acdm:** respect AOBT ([5b1f5f5](https://github.com/flightstrips/FlightStrips/commit/5b1f5f51ead93ec7908e8bc3feee1b525cdac60d))


### Bug Fixes

* reset strip lifecycle on arrival refiles ([e5dbb46](https://github.com/flightstrips/FlightStrips/commit/e5dbb46c8949cce500e1389a4d92edfb5f094d79))

## [0.29.2](https://github.com/flightstrips/FlightStrips/compare/backend/v0.29.1...backend/v0.29.2) (2026-05-10)


### Bug Fixes

* allow force assume during transfers ([82943e3](https://github.com/flightstrips/FlightStrips/commit/82943e3536da6b30052b29bb70a9ce57252921b0))

## [0.29.1](https://github.com/flightstrips/FlightStrips/compare/backend/v0.29.0...backend/v0.29.1) (2026-05-10)


### Bug Fixes

* correct next controller displays ([b8bfabf](https://github.com/flightstrips/FlightStrips/commit/b8bfabfc14feb5671ab1a218489460d369fae535))
* keep hidden departure strips hidden ([51ecad9](https://github.com/flightstrips/FlightStrips/commit/51ecad9c461559ef3255e92a4aed074206e4d14e))
* prefer primary owner for cross-coupled sectors ([3250ecd](https://github.com/flightstrips/FlightStrips/commit/3250ecdfaae46d93417cbdf2030fa3830120c78a))
* require cross-coupled next-sector frequencies ([ac56a2c](https://github.com/flightstrips/FlightStrips/commit/ac56a2c7ab94fff36d50f06deeec100eed205ce0))

## [0.29.0](https://github.com/flightstrips/FlightStrips/compare/backend/v0.28.0...backend/v0.29.0) (2026-05-10)


### Features

* **ACDM:** add adverse condition floors ([4c478c8](https://github.com/flightstrips/FlightStrips/commit/4c478c8066e0705df8fd62878242e6a4bdc5e431))
* **ACDM:** add destination spacing ([2ec1dff](https://github.com/flightstrips/FlightStrips/commit/2ec1dffc3c9e292da85d446976544d4aa7c94721))
* **ACDM:** add wake spacing ([d8dd112](https://github.com/flightstrips/FlightStrips/commit/d8dd11289e9c09b3ba15658ab84c3f1a79eca966))
* **ACDM:** broadcast local status updates ([117490c](https://github.com/flightstrips/FlightStrips/commit/117490c1ea09c0a54f28b70caefe31d813222be7))
* **ACDM:** clear local snapshots on slave sync ([2367075](https://github.com/flightstrips/FlightStrips/commit/236707520b5e73ec34be26d868dc5eac966c356a))
* **ACDM:** drop legacy taxi fields ([9fd10c5](https://github.com/flightstrips/FlightStrips/commit/9fd10c50279d2292e5449e449efaf77f123598c2))
* **ACDM:** expand departure CDM engine ([80fe451](https://github.com/flightstrips/FlightStrips/commit/80fe451dfdcc7dfdc3556f03350bed117b91bd3a))
* **ACDM:** harden sync persistence ([1ca74b2](https://github.com/flightstrips/FlightStrips/commit/1ca74b2ba748a74690e4eb0a1622f76c7857f893))
* **ACDM:** prioritize CTOT and sync LVP ([dec7f8e](https://github.com/flightstrips/FlightStrips/commit/dec7f8e9df829210033db044ad0b3334d66c7dd4))
* **ACDM:** recalc master sync changes ([2556bd1](https://github.com/flightstrips/FlightStrips/commit/2556bd1df30190828b738d1ae57402be7b5f1e84))
* **ACDM:** return final CLX TOBT update ([006ff54](https://github.com/flightstrips/FlightStrips/commit/006ff5485ff2bd3e98009521db303a7af64e816e))
* **ACDM:** sync EOBT to EuroScope ([edab28c](https://github.com/flightstrips/FlightStrips/commit/edab28c6e08e0075e0c9ccf2b5504f5bfde2025d))
* **ACDM:** sync EOBT TOBT recalculation ([d7aaf18](https://github.com/flightstrips/FlightStrips/commit/d7aaf1844765315dcf87989dd4bf49db88f5f81b))
* **ACDM:** unify TOBT taxi resolution ([367ab1c](https://github.com/flightstrips/FlightStrips/commit/367ab1cca7be0ba89a4ec774456062be8b15bd70))
* **cdm:** add standalone sequence page ([4ee51da](https://github.com/flightstrips/FlightStrips/commit/4ee51da5fa1b9a46074c9b0f3e3a74f0d97a54f1))
* **SEQ:** startup ready ([72b66d6](https://github.com/flightstrips/FlightStrips/commit/72b66d62d5e3371d6720b793773c0cc0a59e9d27)), closes [#202](https://github.com/flightstrips/FlightStrips/issues/202)
* support sector-aware next display ([a7915f7](https://github.com/flightstrips/FlightStrips/commit/a7915f7b7c5b14464ac260a5e33b5a449a297c2c))


### Bug Fixes

* **ACDM:** enforce cdm_ready flow ([232d19f](https://github.com/flightstrips/FlightStrips/commit/232d19f1a705fc8ee2119da43025137c4dfd4576))
* **ACDM:** restore FlightStrips master recovery ([51908cc](https://github.com/flightstrips/FlightStrips/commit/51908ccf8bd4869f5efa594cef08576cbb2285cf))
* **ACDM:** use ready flow for CdmReady ([91f5b91](https://github.com/flightstrips/FlightStrips/commit/91f5b91e6d16f8d046c7bb9dc20c9b87adbcb350))
* ensure multiple frontend clients get updated ([200acda](https://github.com/flightstrips/FlightStrips/commit/200acda879217a0c9e8440704972490966143b57))

## [0.28.0](https://github.com/flightstrips/FlightStrips/compare/backend/v0.27.1...backend/v0.28.0) (2026-05-04)


### Features

* **obs:** track and display master EuroScope client ([7c58fe1](https://github.com/flightstrips/FlightStrips/commit/7c58fe1299c06b039145e331559bab6552eee85e))


### Bug Fixes

* **pdc:** restrict request validations to NOT_CLEARED bay ([b434d5e](https://github.com/flightstrips/FlightStrips/commit/b434d5ee4b914705695deddcc4d5a14d03f78473))
* **pdc:** suppress Hoppie standby for auto-cleared requests ([310f80f](https://github.com/flightstrips/FlightStrips/commit/310f80fc4127361fb32ddcdf9e8052db8bd8bd96))
* **routes:** correct pathing to high alpha stands ([21aa358](https://github.com/flightstrips/FlightStrips/commit/21aa358aa25f5878b4d7313e36f7e45def5c28f7))

## [0.27.1](https://github.com/flightstrips/FlightStrips/compare/backend/v0.27.0...backend/v0.27.1) (2026-05-03)


### Bug Fixes

* **cdm:** recalculate on master enable ([17c479b](https://github.com/flightstrips/FlightStrips/commit/17c479b76527106924a61401b3a093c714214a7e))
* **cdm:** sync master TSAT/TTOT exports to vIFF ([4a0fa2a](https://github.com/flightstrips/FlightStrips/commit/4a0fa2a6c28715b71e3f1278f7a1dfc3300e3efd))

## [0.27.0](https://github.com/flightstrips/FlightStrips/compare/backend/v0.26.0...backend/v0.27.0) (2026-05-01)


### Features

* **strips:** gate frontend actions on active validation status ([be251cd](https://github.com/flightstrips/FlightStrips/commit/be251cd8c8c3e206df74d43a17e7c2e5a9a04a71))


### Bug Fixes

* correct transfer cancellation initiator rendering and owned-strip ES arrival handover ([6a0429d](https://github.com/flightstrips/FlightStrips/commit/6a0429d95258a93e8f4a8eb8bab95b60589174ad))
* **routes:** add route-scoped owner overrides to resolve GWA transit sector through TE ([1ca1b73](https://github.com/flightstrips/FlightStrips/commit/1ca1b733d3dc0bd735e22f4aaf5cbea2e5a53904))
* **routes:** expand EKCH arrival route coverage for transit sectors and missing stands ([0b71cec](https://github.com/flightstrips/FlightStrips/commit/0b71cec78751b65a374a7222e0c30abe8f7117fb))

## [0.26.0](https://github.com/flightstrips/FlightStrips/compare/backend/v0.25.0...backend/v0.26.0) (2026-04-30)


### Features

* **strips:** add CLX dialogue validation ([6e9dac0](https://github.com/flightstrips/FlightStrips/commit/6e9dac0c8ed141cb33ec41246d00c2fcca812c5b))
* **strips:** add editable RNAV capability updates ([b38270e](https://github.com/flightstrips/FlightStrips/commit/b38270e523912442c60df23c8c61166fde1a3099))


### Bug Fixes

* **strips:** allow RNAV heading vectors ([afe8705](https://github.com/flightstrips/FlightStrips/commit/afe8705c6e1b8398a15a7414df83e4c3e62ca27d))
* **strips:** improve CLX validation updates ([9362b27](https://github.com/flightstrips/FlightStrips/commit/9362b279d9a0871d9c54047d14005f012cd2e73b))
* **strips:** resize validation status highlights ([8ad7a71](https://github.com/flightstrips/FlightStrips/commit/8ad7a71c54ccaa65fda076fbb90549516d72468f)), closes [#186](https://github.com/flightstrips/FlightStrips/issues/186)
* **websocket:** prevent stale client metrics ([06148a0](https://github.com/flightstrips/FlightStrips/commit/06148a0a10dd289694e04f51fcc366b5526a01ca))


### Performance Improvements

* **strips:** collapse redundant strip reload queries ([b43848e](https://github.com/flightstrips/FlightStrips/commit/b43848edae406478c4a2d04fbe67acbc387d90f7))

## [0.25.0](https://github.com/flightstrips/FlightStrips/compare/backend/v0.24.2...backend/v0.25.0) (2026-04-29)


### Features

* **strips:** add TWR+GND layout ([85b28a5](https://github.com/flightstrips/FlightStrips/commit/85b28a5e1d646e7e886dac6fa01fac78a5db6d72))


### Bug Fixes

* **strips:** preserve airborne sync ([1c09f5f](https://github.com/flightstrips/FlightStrips/commit/1c09f5f56fc0c0b7460c7240e2673569cd3b9be9))
* **strips:** preserve departure lineup sync ([18a2c34](https://github.com/flightstrips/FlightStrips/commit/18a2c349b0d5b0a43ed43c1e14dd1ccfaac3b3c6))


### Performance Improvements

* **strips:** reduce sync query fanout ([49ac666](https://github.com/flightstrips/FlightStrips/commit/49ac6667bf87efcbd76b785696717912dd4e7d9d))

## [0.24.2](https://github.com/flightstrips/FlightStrips/compare/backend/v0.24.1...backend/v0.24.2) (2026-04-28)


### Bug Fixes

* **sectors:** honor airborne owner order ([c30d7ae](https://github.com/flightstrips/FlightStrips/commit/c30d7ae4e68ba038d7d2a4abc0924d2d06230151))
* **strips:** correct final approach region loading ([13ac14a](https://github.com/flightstrips/FlightStrips/commit/13ac14a55c3123fd173ee5f64c1b7d3bdf4a2932))
* **strips:** preserve sequence on no-op sync updates ([5a4ab0b](https://github.com/flightstrips/FlightStrips/commit/5a4ab0bf20ce1f06dd192f7d3aceeaa5793d94ce))


### Performance Improvements

* **strips:** batch EuroScope sync processing ([f1ee21f](https://github.com/flightstrips/FlightStrips/commit/f1ee21fbd64c1e76a820452238d72385d8638e5e))
* **websocket:** reduce strip update db fanout ([f8a6a26](https://github.com/flightstrips/FlightStrips/commit/f8a6a2686cdd673f35e776543de17ea266496fc9))

## [0.24.1](https://github.com/flightstrips/FlightStrips/compare/backend/v0.24.0...backend/v0.24.1) (2026-04-27)


### Bug Fixes

* disable broken landing validation ([2df30a3](https://github.com/flightstrips/FlightStrips/commit/2df30a3f45192c29475dfead53fa912a4b8f06e1))

## [0.24.0](https://github.com/flightstrips/FlightStrips/compare/backend/v0.23.3...backend/v0.24.0) (2026-04-26)


### Features

* **strips:** add EKCH final approach funnels ([712c9c5](https://github.com/flightstrips/FlightStrips/commit/712c9c537a7519aabcd0444be857241a5a7deb6e))

## [0.23.3](https://github.com/flightstrips/FlightStrips/compare/backend/v0.23.2...backend/v0.23.3) (2026-04-26)


### Bug Fixes

* **strips:** clear arrival runway state on backward move ([b5b7f6c](https://github.com/flightstrips/FlightStrips/commit/b5b7f6cca3f7998e9627abb11e46a5c7e12e4fb5))
* **strips:** correct arrival coordination flow ([56f3669](https://github.com/flightstrips/FlightStrips/commit/56f366959cf8dbf7dea82febd41a3b5f36987243))
* **strips:** keep runway-cleared strips at top of runway bays ([d58dd3a](https://github.com/flightstrips/FlightStrips/commit/d58dd3a3eece1dc5d11b96e426be71be3e83c224))

## [0.23.2](https://github.com/flightstrips/FlightStrips/compare/backend/v0.23.1...backend/v0.23.2) (2026-04-25)


### Bug Fixes

* issues during connect ([8c62635](https://github.com/flightstrips/FlightStrips/commit/8c62635b9e7e19d159f3234ded482c2985874160))
* **sessions:** restrict EKCH sector ownership by callsign prefix ([9792979](https://github.com/flightstrips/FlightStrips/commit/9792979ae60e153abb8a660f249cab51f3ebfcfc))
* **strips:** allow force assume during validation ([8f4ff48](https://github.com/flightstrips/FlightStrips/commit/8f4ff485509501a2994f6256fd3cded33c5dcf20))
* **strips:** correct EKCH runway 12/30 vacate detection ([769c469](https://github.com/flightstrips/FlightStrips/commit/769c4694a134b4f7cdb48a92084ea04e5073b32b))

## [0.23.1](https://github.com/flightstrips/FlightStrips/compare/backend/v0.23.0...backend/v0.23.1) (2026-04-25)


### Bug Fixes

* **runway:** scope auto-confirm to same runway only ([1546ea8](https://github.com/flightstrips/FlightStrips/commit/1546ea85e370bb441d788f84d94783565c926f18))
* **strip:** trigger route recalculation when arrival stand is assigned ([febee1d](https://github.com/flightstrips/FlightStrips/commit/febee1d879cbe568f2134657a03c8ff6cefaa297))

## [0.23.0](https://github.com/flightstrips/FlightStrips/compare/backend/v0.22.0...backend/v0.23.0) (2026-04-25)


### Features

* observability update ([8c340fa](https://github.com/flightstrips/FlightStrips/commit/8c340fa83de91cc53133270e1f0bb06aa6d2f08a))

## [0.22.0](https://github.com/flightstrips/FlightStrips/compare/backend/v0.21.1...backend/v0.22.0) (2026-04-25)


### Features

* allow cross coupled frequencies to change sectors ([14ef576](https://github.com/flightstrips/FlightStrips/commit/14ef576e306cc061c8b46e9c332aa4cb1470f83a))
* duplicate squawk validation ([a556ebc](https://github.com/flightstrips/FlightStrips/commit/a556ebc6c71ba6456c8d184c122d7dd522987944))
* **observer:** add read-only observer mode ([f919dc4](https://github.com/flightstrips/FlightStrips/commit/f919dc49a259610def9366037f4a8e8075d3c555))
* **plugin-sync:** alert runway config mismatches ([e0363ad](https://github.com/flightstrips/FlightStrips/commit/e0363ad35be80a47a2d96d90212916cfd02f274e))
* **validation:** add ctot validation ([e8380c9](https://github.com/flightstrips/FlightStrips/commit/e8380c9419062edab2453cdcd22beacd4020ecd7))
* **validation:** add custom pdc validation ([ea84795](https://github.com/flightstrips/FlightStrips/commit/ea847950d6e3ff992af005a2e0833557519c9cfc))
* **validation:** add invalid pdc validation ([607b354](https://github.com/flightstrips/FlightStrips/commit/607b35444f6a443cdba85200df0c27855a4ec59c))
* **validation:** add landing clearance validation ([61429e5](https://github.com/flightstrips/FlightStrips/commit/61429e5120d434a6727b02fb4f25172bc9ca9169))
* **validation:** add no-stand validation ([0d20fe4](https://github.com/flightstrips/FlightStrips/commit/0d20fe4bb62b13bd44d95af3d5e491b263e9f4cc))
* **validation:** add runway type validation ([5e57b72](https://github.com/flightstrips/FlightStrips/commit/5e57b7282852597a13ec4e5d94c19edbb4054b9c))
* **validation:** add taxiway type validation ([dc62335](https://github.com/flightstrips/FlightStrips/commit/dc6233593b4d0dedd82febbc54c358edae9b75b4))
* wrong squawk validation ([026a3cc](https://github.com/flightstrips/FlightStrips/commit/026a3cc1803b925367317c25ae712df3d3d484e4))


### Bug Fixes

* block departure strips in arrival bays ([535ef92](https://github.com/flightstrips/FlightStrips/commit/535ef92d0b90fff078fe16e3976591ee953e03ec))
* **sync:** preserve advanced bays during blank failover sync ([6b8b344](https://github.com/flightstrips/FlightStrips/commit/6b8b344c77d3b0fa3e8757957ea40fd4f9ce3ecc))
* **sync:** preserve blank failover route identity ([6d24e0a](https://github.com/flightstrips/FlightStrips/commit/6d24e0ad20456da1372ae3b7b5970a3f68a2ae5f))
* use online position for master on vIFF network ([847a7a4](https://github.com/flightstrips/FlightStrips/commit/847a7a407ede06a31c4d59cbba4d886ec1e74fee))

## [0.21.1](https://github.com/flightstrips/FlightStrips/compare/backend/v0.21.0...backend/v0.21.1) (2026-04-23)


### Bug Fixes

* **backend:** suppress stale controller offline events ([3050042](https://github.com/flightstrips/FlightStrips/commit/3050042d22a45e90a0f032b18bf06acf97b282f3))
* misleading error log when controller log off ([010e746](https://github.com/flightstrips/FlightStrips/commit/010e746152f0dc613571365cb3318600884f2df1))
* **pdc:** stabilize clearance confirmation sync ([27e8314](https://github.com/flightstrips/FlightStrips/commit/27e83142aaed4fa0b3fe938ec530bcb8164fec4b))

## [0.21.0](https://github.com/flightstrips/FlightStrips/compare/backend/v0.20.0...backend/v0.21.0) (2026-04-21)


### Features

* new metrics ([69aa8ef](https://github.com/flightstrips/FlightStrips/commit/69aa8ef1d7fef2e874b042e6f0ef5bb4bcb00274))

## [0.20.0](https://github.com/flightstrips/FlightStrips/compare/backend/v0.19.1...backend/v0.20.0) (2026-04-18)


### Features

* add validation status framework (task-146-00) ([222d7bb](https://github.com/flightstrips/FlightStrips/commit/222d7bbe605c2395c1f02f8dc7836e3fafc7b25d))


### Bug Fixes

* observability ([9999859](https://github.com/flightstrips/FlightStrips/commit/99998599ab62b7f10747371cc57a981e3280e0a4))

## [0.19.1](https://github.com/flightstrips/FlightStrips/compare/backend/v0.19.0...backend/v0.19.1) (2026-04-18)


### Bug Fixes

* frontend client metrics ([d246ed1](https://github.com/flightstrips/FlightStrips/commit/d246ed1f34c09a49bb19c40f31d7cadf5c4439f1))

## [0.19.0](https://github.com/flightstrips/FlightStrips/compare/backend/v0.18.0...backend/v0.19.0) (2026-04-17)


### Features

* add web PDC flow ([237f75a](https://github.com/flightstrips/FlightStrips/commit/237f75a4fb7e50bf19580e54528b288a3f50531f))
* observability ([38d2669](https://github.com/flightstrips/FlightStrips/commit/38d26692d30322f12d9ca87b42c084588d5f37d9))


### Bug Fixes

* aircraft disconnected to debug ([354c895](https://github.com/flightstrips/FlightStrips/commit/354c895a69050e1a85a01a04ca0f1e5d0a933db9))

## [0.18.0](https://github.com/flightstrips/FlightStrips/compare/backend/v0.17.2...backend/v0.18.0) (2026-04-16)


### Features

* top down coverage ([48ddb6e](https://github.com/flightstrips/FlightStrips/commit/48ddb6ed52e1a1848093437aeae86417b0d89bfb))

## [0.17.2](https://github.com/flightstrips/FlightStrips/compare/backend/v0.17.1...backend/v0.17.2) (2026-04-14)


### Bug Fixes

* arrivals going to D_TWR when C_TWR is not online ([3260d1d](https://github.com/flightstrips/FlightStrips/commit/3260d1d3b133dd58f925dc2d2a00570eeeb8710a))
* do not delete aircraft due to reconect ([3bcb27c](https://github.com/flightstrips/FlightStrips/commit/3bcb27c278a7f17f9745dbc61d347184c31012bc))

## [0.17.1](https://github.com/flightstrips/FlightStrips/compare/backend/v0.17.0...backend/v0.17.1) (2026-04-13)


### Bug Fixes

* pdc not working ([8165dbf](https://github.com/flightstrips/FlightStrips/commit/8165dbf07df367bc09dc89626756dc2e3ff64855))

## [0.17.0](https://github.com/flightstrips/FlightStrips/compare/backend/v0.16.0...backend/v0.17.0) (2026-04-12)


### Features

* auto generate squawk for new strips ([8de203d](https://github.com/flightstrips/FlightStrips/commit/8de203d07c47f8b652879029d0ff229391301b19))
* CLR / PDC tag items and funnctions ([13a5f6e](https://github.com/flightstrips/FlightStrips/commit/13a5f6ebe590091812c9552ecfd054cdbfeafe5c))
* pdc remarks ([8179aea](https://github.com/flightstrips/FlightStrips/commit/8179aea9b93d8540d8041a12052566710a017b14))
* sync go around sound ([b4f6482](https://github.com/flightstrips/FlightStrips/commit/b4f64827dc7dd6dbbf42216c595bc64372030e6c))


### Bug Fixes

* departure frequency for PDCs ([cf6e858](https://github.com/flightstrips/FlightStrips/commit/cf6e858160b9ab8b4e928e5ce501e87b75206cb0))
* pdc setting clear flag ([25dfecd](https://github.com/flightstrips/FlightStrips/commit/25dfecd0c133904c2ec4dd30f7043b7ea0994d0b))
* wrong owner order for K_DEP ([2a4190e](https://github.com/flightstrips/FlightStrips/commit/2a4190ee58ce59a25163562f8104a193464c853c))

## [0.16.0](https://github.com/flightstrips/FlightStrips/compare/backend/v0.15.1...backend/v0.16.0) (2026-04-11)


### Features

* Add connection selector ([c3b0ebf](https://github.com/flightstrips/FlightStrips/commit/c3b0ebfc2b2c1ff8d845e31e449aab477be98682))
* delay tag drop to after aircraft has landed ([be217b2](https://github.com/flightstrips/FlightStrips/commit/be217b2d0277c039e1518f8c6fb185015fd7db06))
* Detect landing and move strip to TWY ARR when vacated ([a12892d](https://github.com/flightstrips/FlightStrips/commit/a12892d29032ff3b30a10df2a125cf27ae2ed1b6))
* erase heading, cleared altitude ([37c2360](https://github.com/flightstrips/FlightStrips/commit/37c236046edf6545ed5e35ca1f625561cfce7f73))
* Implement CDM backend and EuroScope flow ([51d6a77](https://github.com/flightstrips/FlightStrips/commit/51d6a77676da6e211e5df9a274d067db1c02c529))


### Bug Fixes

* correctly handle assume after missed ([991c324](https://github.com/flightstrips/FlightStrips/commit/991c324fb153cd4510a5be11a53be074bbd81c3f))
* ensure only twy-lwr bay is used when only tower is online ([d598054](https://github.com/flightstrips/FlightStrips/commit/d59805413de5b5c6dc20fe3f3bf3e10dd2bd20a3))
* remove duplicate log ([43f25dd](https://github.com/flightstrips/FlightStrips/commit/43f25dd8b8b597c74ccb557ff237afb9cb36c988))

## [0.15.1](https://github.com/flightstrips/FlightStrips/compare/backend/v0.15.0...backend/v0.15.1) (2026-04-07)


### Bug Fixes

* breaking when switching master with a lot of controllers online ([2b2cf90](https://github.com/flightstrips/FlightStrips/commit/2b2cf90c1dc56df6c8a0c567355205e0587adb55))
* support login event ([704a211](https://github.com/flightstrips/FlightStrips/commit/704a211c5af9a21f2ce7d1b7c6e225e5f17f7e58))

## [0.15.0](https://github.com/flightstrips/FlightStrips/compare/backend/v0.14.0...backend/v0.15.0) (2026-04-06)


### Features

* Set aircraft state to PARKED when in STAND bay ([a0ef3ea](https://github.com/flightstrips/FlightStrips/commit/a0ef3eae8a6a194e7d642c181d6e1a04d3466233))
* Support 30/22R runway configuration ([07739c6](https://github.com/flightstrips/FlightStrips/commit/07739c66fca2f60f474d07fcfb07147e2a3a989b))

## [0.14.0](https://github.com/flightstrips/FlightStrips/compare/backend/v0.13.0...backend/v0.14.0) (2026-03-31)


### Features

* enable movement of tactical strips ([1528c8d](https://github.com/flightstrips/FlightStrips/commit/1528c8df2d968f15048ae1de46bd8566088acacf))


### Bug Fixes

* adjust log levels ([d78163a](https://github.com/flightstrips/FlightStrips/commit/d78163a4739124d49703831215c2ec470e897e8c))
* arrival route calculation ([18ebc3d](https://github.com/flightstrips/FlightStrips/commit/18ebc3d4e2e6f9bbc1d24ce385ba2028d29151f0))
* coordination of points ([89e40a2](https://github.com/flightstrips/FlightStrips/commit/89e40a2828d287f0fce150ebadf0d369ec649df8))
* do not process pdc if strip is already cleared ([e004f51](https://github.com/flightstrips/FlightStrips/commit/e004f51a019656d17e7b4e02b868d3615d57d68b))
* send default altitude back to ES if set ([77301b0](https://github.com/flightstrips/FlightStrips/commit/77301b0e5274063db07104cd25c6b400c1ace7af))

## [0.13.0](https://github.com/flightstrips/FlightStrips/compare/backend/v0.12.0...backend/v0.13.0) (2026-03-29)


### Features

* added web-pdc ([6fdc590](https://github.com/flightstrips/FlightStrips/commit/6fdc5904a91e51dd1d595983b0137d9adadb8379))
* auto set altitude ([e0332a5](https://github.com/flightstrips/FlightStrips/commit/e0332a5abb15d001e36361a55b40e381cdb9bc5a))

## [0.12.0](https://github.com/flightstrips/FlightStrips/compare/backend/v0.11.0...backend/v0.12.0) (2026-03-28)


### Features

* gaurd metar decoding behind S3 rating or higher ([e7bcf94](https://github.com/flightstrips/FlightStrips/commit/e7bcf94e4d57f9221001fd47d1466f20fbae7deb))
* missed approach ([c12e3b5](https://github.com/flightstrips/FlightStrips/commit/c12e3b503b46a04749245f967bf5296e6c4097f3))
* Runway status ([3514fa6](https://github.com/flightstrips/FlightStrips/commit/3514fa6b7feae51b6db9044c7560c7d6318a841e))

## [0.11.0](https://github.com/flightstrips/FlightStrips/compare/backend/v0.10.4...backend/v0.11.0) (2026-03-27)


### Features

* upper TWY DEP strip moves to lower bay when assumed by tower ([299cd45](https://github.com/flightstrips/FlightStrips/commit/299cd45509ca0486dd253602fecfe9008cce0d91))


### Bug Fixes

* apron single controller always gets AAAD layout ([e6f4a13](https://github.com/flightstrips/FlightStrips/commit/e6f4a13a914c5dd7a46b5f2d5c3975370fa0082e))
* confirmed runway strips no longer turn red when new strip arrives ([bf87d57](https://github.com/flightstrips/FlightStrips/commit/bf87d57bfd6b6e373c1c237fa51bbd5af37473e2))
* dual login same position receives correct layout on connect ([44b547a](https://github.com/flightstrips/FlightStrips/commit/44b547aedc05cdf5b6927b7d0ca48bf260189a4f))
* move strip when transfering to tower from hidden tower bay ([94e6e52](https://github.com/flightstrips/FlightStrips/commit/94e6e526343fda371ded247b93eb82483a990302))
* taxi bay no longer reverts when ground state is TAXI ([9ef5173](https://github.com/flightstrips/FlightStrips/commit/9ef517355eb19e7328f8830e74b4974f6e3a6e94))
* update layout on freqency change ([280dea2](https://github.com/flightstrips/FlightStrips/commit/280dea29200fa3eee5c8d25234387b1e17217a95))

## [0.10.4](https://github.com/flightstrips/FlightStrips/compare/backend/v0.10.3...backend/v0.10.4) (2026-03-24)


### Bug Fixes

* arrivals not going in the correct bay ([41234a9](https://github.com/flightstrips/FlightStrips/commit/41234a95d35fcf8c12f7786f3ba7208132ceea2b))

## [0.10.3](https://github.com/flightstrips/FlightStrips/compare/backend/v0.10.2...backend/v0.10.3) (2026-03-24)


### Bug Fixes

* change runway? ([a25ed18](https://github.com/flightstrips/FlightStrips/commit/a25ed180774d8f00d467a80db748dc13afb138d8))
* delivery next freq ([6f90531](https://github.com/flightstrips/FlightStrips/commit/6f905313261ce24f176d1c6884c0895da9d3dd0f))

## [0.10.2](https://github.com/flightstrips/FlightStrips/compare/backend/v0.10.1...backend/v0.10.2) (2026-03-24)


### Bug Fixes

* arrival routes ([bf6d33c](https://github.com/flightstrips/FlightStrips/commit/bf6d33c11068a254510c84eba3f627828c6d0492))
* arrivals should always come into arr_hidden ([3556122](https://github.com/flightstrips/FlightStrips/commit/355612229d065553e3ce1893620a187160c6fa21))
* prev_owner added for delivery after they give clearance ([ea51f4d](https://github.com/flightstrips/FlightStrips/commit/ea51f4d9df616134f134394fd738cd4b5d14e4eb))
* push strips to noncleared bay ([59b0f83](https://github.com/flightstrips/FlightStrips/commit/59b0f833bd8597932a2ed518b6a7538913458f04))
* sending invalid pdcs ([ccf3e6b](https://github.com/flightstrips/FlightStrips/commit/ccf3e6b1751c6c14fe067f9b782d47c5bc106183))

## [0.10.1](https://github.com/flightstrips/FlightStrips/compare/backend/v0.10.0...backend/v0.10.1) (2026-03-24)


### Bug Fixes

* arrivals not showing up ([899c2b4](https://github.com/flightstrips/FlightStrips/commit/899c2b4ea0682628f01f7b746ec9ffdaf569da5f))
* missing airborne controller ([4b812a5](https://github.com/flightstrips/FlightStrips/commit/4b812a57847115886fd7bdad2b8aa25d247ec42b))
* pdc required to specfic aircraft type ([e58ba94](https://github.com/flightstrips/FlightStrips/commit/e58ba9496297cc4ca4de367f58136dd37c8eba09))

## [0.10.0](https://github.com/flightstrips/FlightStrips/compare/backend/v0.9.2...backend/v0.10.0) (2026-03-23)


### Features

* Fast CDM ready ([6e3f3ae](https://github.com/flightstrips/FlightStrips/commit/6e3f3ae6f80e913f0dfcf566c22f7ae1ee616b02))
* Sync ES CDM data to backend ([5a4111c](https://github.com/flightstrips/FlightStrips/commit/5a4111c10eee4f86b4dc7284d0989a76b94db7bf))


### Bug Fixes

* able to disable fast CDM path ([ca186d6](https://github.com/flightstrips/FlightStrips/commit/ca186d6578bf91cfc00c327995e1c150b74c7925))
* auto-handover no longer requires airborne controller to be connected to FS ([deb2b23](https://github.com/flightstrips/FlightStrips/commit/deb2b23aa6af7ff87c04a28314f6f76071cd11e3))

## [0.9.2](https://github.com/flightstrips/FlightStrips/compare/backend/v0.9.1...backend/v0.9.2) (2026-03-22)


### Bug Fixes

* atis ([63e0b23](https://github.com/flightstrips/FlightStrips/commit/63e0b230ba629365c2d63e9f68bcab866b8f5e97))

## [0.9.1](https://github.com/flightstrips/FlightStrips/compare/backend/v0.9.0...backend/v0.9.1) (2026-03-22)


### Bug Fixes

* broadcast ALB event to sender as well ([b2a494d](https://github.com/flightstrips/FlightStrips/commit/b2a494dee0eafe1143ba375ef27ee846f821377d))

## [0.9.0](https://github.com/flightstrips/FlightStrips/compare/backend/v0.8.3...backend/v0.9.0) (2026-03-20)


### Features

* add debug logging in airborne controller resolution ([cfe9974](https://github.com/flightstrips/FlightStrips/commit/cfe9974f15ba1cfd3ad192020aac06c91853eda6))
* add force assume strip command ([f3c68a9](https://github.com/flightstrips/FlightStrips/commit/f3c68a920aed45662a749032eee66a33abdcce87))
* Correct PDC ([8930e27](https://github.com/flightstrips/FlightStrips/commit/8930e27512f251c756ce38395989be0f2a5666c5))
* Create IFR / VFR flightplan ([07a158b](https://github.com/flightstrips/FlightStrips/commit/07a158b4fc96059fcf77e3002f1ea517f914c443))
* enforce strip ownership when moving strips ([2fb702d](https://github.com/flightstrips/FlightStrips/commit/2fb702df44cbc011655a7b88dca167743c2918d1))
* gate frontend connections behind active euroscope client ([4f06f3d](https://github.com/flightstrips/FlightStrips/commit/4f06f3dae917c312bfff3f5be95453014994e07c))
* Pull ATIS if available ([92fa0b2](https://github.com/flightstrips/FlightStrips/commit/92fa0b22e75f3f8ace6501785d23c645a6dba76b))
* Request strips ([a9d1a46](https://github.com/flightstrips/FlightStrips/commit/a9d1a46407e75708e0b3f35776672bbb7b8e4771))
* **sids:** source available SIDs from EuroScope sync event ([43a1f1f](https://github.com/flightstrips/FlightStrips/commit/43a1f1f6eaa82bbb854a4967f7a5bf8e5705e8bd))
* trigger layout update after active runway change ([2089ad7](https://github.com/flightstrips/FlightStrips/commit/2089ad76b9439aec3152e0920d8d309df1c6f8f3))


### Bug Fixes

* align de-ice bay constant and validate tactical strip bay ([cd16578](https://github.com/flightstrips/FlightStrips/commit/cd16578a38aa2b15778f952bd02eb8eb22861449))
* allow frontend to wait for ES connection ([c4641ea](https://github.com/flightstrips/FlightStrips/commit/c4641eaeee43ca08619cbc401a611e707b3afd1b))
* backend tests ([0a27a70](https://github.com/flightstrips/FlightStrips/commit/0a27a70d7bcc450bad6f0b5f6bcd415c7b461284))
* broadcast bulk bay event on strip sequence recalculation ([2e1c0ca](https://github.com/flightstrips/FlightStrips/commit/2e1c0ca091ffedb092c214bb68ae638c966ce92c))
* correct bay names ([fc1f085](https://github.com/flightstrips/FlightStrips/commit/fc1f085ea3318359d7c83feff67c0c144d53900c))
* disingenuous between FP and no FP ([aa87d4f](https://github.com/flightstrips/FlightStrips/commit/aa87d4f39661a2286cee90e09d647af10b7a5cd1))
* force assume ([de96249](https://github.com/flightstrips/FlightStrips/commit/de9624995a38ecbf11a0301d3325943368570798))
* ground states + force assume ([ee57f72](https://github.com/flightstrips/FlightStrips/commit/ee57f7267fa2fb319c31e4da59eb5d8ae780a130))
* handle errors on backend and frontend ([a8cda2a](https://github.com/flightstrips/FlightStrips/commit/a8cda2a610f2980efa5e42a56f6d4f24eda77649))
* missing layout ([297af2f](https://github.com/flightstrips/FlightStrips/commit/297af2f82ab069d1c50d04548f05e54f9bcd0a4b))
* service test ([66c63c5](https://github.com/flightstrips/FlightStrips/commit/66c63c5744f86bf37eda06233d3ed7aeeb53a591))
* transfer to airborne did not work for manual transfer ([815a176](https://github.com/flightstrips/FlightStrips/commit/815a176b7aeabca9c9641f1910e6b7a11c4f097a))

## [0.8.3](https://github.com/flightstrips/FlightStrips/compare/backend/v0.8.2...backend/v0.8.3) (2026-03-15)


### Bug Fixes

* departure getting wrong bay ([a7a9e01](https://github.com/flightstrips/FlightStrips/commit/a7a9e013eb6b74b9dad0c77e9f9134412f6a2e4c))
* Vatsim auth ([95993da](https://github.com/flightstrips/FlightStrips/commit/95993da6755b263eb18c3b75fec1ccb3c6120302))

## [0.8.2](https://github.com/flightstrips/FlightStrips/compare/backend/v0.8.1...backend/v0.8.2) (2026-03-14)


### Bug Fixes

* server address ([981dae5](https://github.com/flightstrips/FlightStrips/commit/981dae56e7b1b38eff6838dec3bfbc5c994ce16f))

## [0.8.1](https://github.com/flightstrips/FlightStrips/compare/backend/v0.8.0...backend/v0.8.1) (2026-03-14)


### Bug Fixes

* missing .env ([e9c1c00](https://github.com/flightstrips/FlightStrips/commit/e9c1c009a73eb22040ca3c354552cb2c391c747c))

## [0.8.0](https://github.com/flightstrips/FlightStrips/compare/backend/v0.7.1...backend/v0.8.0) (2026-03-14)


### Features

* Allow assuming strip with no owner ([eabca16](https://github.com/flightstrips/FlightStrips/commit/eabca16e641e60fc8d75f6b363b2af5c3f721a0c))
* Assign runway ([1c21816](https://github.com/flightstrips/FlightStrips/commit/1c21816cd0ed25407964d70a1bd7991c0be0175c))
* Controller changes ([0052835](https://github.com/flightstrips/FlightStrips/commit/00528350aff4da5d719e4c7f9fa9a1ea74751074))
* Mark non-owner changes as unexpected ([471d2ee](https://github.com/flightstrips/FlightStrips/commit/471d2ee2d8cb9d62097962ad0224a6afcb83cc5a))
* Runway arrival ([a5d4044](https://github.com/flightstrips/FlightStrips/commit/a5d4044f17be50b3f1867d417c4381b164f11676))
* Runway clearence ([138c40a](https://github.com/flightstrips/FlightStrips/commit/138c40a5a1ee36bd5f57df481de39bb173f48965))
* Unexpected changes highlight ([f8afab8](https://github.com/flightstrips/FlightStrips/commit/f8afab868df4637a0ec345f1a8c3311ccfa7a6b5))
* UPR+LWR TWY DEP ([6115e59](https://github.com/flightstrips/FlightStrips/commit/6115e59cc15d5acbaae518f81bc5656a6991e02c))


### Bug Fixes

* auto-assume correctly picks up controllers ([cf61fda](https://github.com/flightstrips/FlightStrips/commit/cf61fda5187483673ddd855d40192ab062038df9))
* better route computation ([8ac2e33](https://github.com/flightstrips/FlightStrips/commit/8ac2e3305d213505a8012fccaa9c563b77009146))
* increase auto hide time ([00fbd70](https://github.com/flightstrips/FlightStrips/commit/00fbd70821800a52cac6b58d2ef026ad293f1249))
* online / offline messages ([e367ea1](https://github.com/flightstrips/FlightStrips/commit/e367ea1a48eb9c8c42f581e02a6d7b457b6e1d12))
* reduce app container image size ([e574a8f](https://github.com/flightstrips/FlightStrips/commit/e574a8f342b6f6823d51b9bc7bab1902ed422ee8))
* unable to assume strip if it had no owner ([35e1707](https://github.com/flightstrips/FlightStrips/commit/35e1707e19be88f8082e33e24513d4f513e5de57))

## [0.7.1](https://github.com/flightstrips/FlightStrips/compare/backend/v0.7.0...backend/v0.7.1) (2026-03-12)


### Bug Fixes

* Runway sync ([6f6fd0b](https://github.com/flightstrips/FlightStrips/commit/6f6fd0b6a0f399bc883ea2c682bdcbe7aa7a5275))

## [0.7.0](https://github.com/flightstrips/FlightStrips/compare/backend/v0.6.0...backend/v0.7.0) (2026-03-12)


### Features

* auto-hide arrival strip from STAND bay after 15 seconds ([78fc8f2](https://github.com/flightstrips/FlightStrips/commit/78fc8f28a0e617e34ab11c00d485d54620fd1f6a))
* controller online/offline grace period and broadcast notifications ([a901d0d](https://github.com/flightstrips/FlightStrips/commit/a901d0d9d19557365beac24c741722fc3c83895b))
* include VFR/no-FP aircraft within 30NM in EuroScope sync ([11374f1](https://github.com/flightstrips/FlightStrips/commit/11374f13d9d3c556cb1dcde7d3aa4745380c5e9c))
* Initial support for ALB ([862846e](https://github.com/flightstrips/FlightStrips/commit/862846e3544a4199406e6b463217a16b3d4f67d4))
* push METAR from backend via atis_update event ([aa02a09](https://github.com/flightstrips/FlightStrips/commit/aa02a09cdc9c69d325dcd38e99e952a9f49d5dae))
* runway auto-assignment, update on config change, fix route trimming ([d1a0893](https://github.com/flightstrips/FlightStrips/commit/d1a089304d01008ec88cf8e7d163e30d60f54f60))
* send backend sync event to connecting EuroScope clients ([d03dc13](https://github.com/flightstrips/FlightStrips/commit/d03dc132d0ca34506be0eb490ed3a75ca7cc8612))


### Bug Fixes

* address post-032-044 review feedback ([cbf0714](https://github.com/flightstrips/FlightStrips/commit/cbf0714324b0263f76052d38d84e2984b6ebfdbf))
* auto-assume logic for cleared strips and controller online ([facefe4](https://github.com/flightstrips/FlightStrips/commit/facefe436bea8a5c68f155c88f50480e35e56653))
* cache METAR in hub and send atis_update on initial connect ([fc8ace3](https://github.com/flightstrips/FlightStrips/commit/fc8ace3c2b404a6390ef7560c2b6fecfef8d5813))
* controller path computation for inbound and cargo stands ([eebe82a](https://github.com/flightstrips/FlightStrips/commit/eebe82a657c296bf53fb19d6addd22df39c1eb86))
* Fix layouts not getting sent to the frontend ([ee41dfc](https://github.com/flightstrips/FlightStrips/commit/ee41dfcff6db639d4e7fdf49c5a03bee0468bccf))
* move airport coordinates from hardcoded plugin map to config file ([91ec78d](https://github.com/flightstrips/FlightStrips/commit/91ec78d3183fb1f0f861e1d9decca3029d8e8d86))
* prevent empty-string bay from being persisted ([22e6d9b](https://github.com/flightstrips/FlightStrips/commit/22e6d9b86ccd25247a94256740df45aec728d5d3))
* route CidOnline through hub channel to prevent data race ([388d452](https://github.com/flightstrips/FlightStrips/commit/388d45282907ade77490a493ec534c592d3b3fb3))
* update bay field when moving strip to bay ([60a8453](https://github.com/flightstrips/FlightStrips/commit/60a845322ccfd7ba20f37301c3ac8f4619e14a7c))

## [0.6.0](https://github.com/flightstrips/FlightStrips/compare/backend/v0.5.0...backend/v0.6.0) (2026-03-08)


### Features

* ES transfer to tower trigger FS coordination ([3c3a0fc](https://github.com/flightstrips/FlightStrips/commit/3c3a0fcb27509ef5397080434b082cfbe22f7f40))

## [0.5.0](https://github.com/flightstrips/FlightStrips/compare/backend/v0.4.0...backend/v0.5.0) (2026-03-08)


### Features

* Auto handoff ([089c3a6](https://github.com/flightstrips/FlightStrips/commit/089c3a6289363ab31b4f5d3e7b4360f390290142))
* Auto layout and adjust privacy page ([5a424cb](https://github.com/flightstrips/FlightStrips/commit/5a424cb3616637be9017cddb96cc516e331d9766))

## [0.4.0](https://github.com/flightstrips/FlightStrips/compare/backend/v0.3.0...backend/v0.4.0) (2026-03-07)


### Features

* Add basic CDM implentation ([146de8c](https://github.com/flightstrips/FlightStrips/commit/146de8c4d38f9aaa5958372264d3d86fc57c63b8))
* Add OTEL for monitoring ([aca637c](https://github.com/flightstrips/FlightStrips/commit/aca637c66afdf863b5c4798442244dd067eff825))
* E2E test harness with record/replay and message validation ([7c4c8a4](https://github.com/flightstrips/FlightStrips/commit/7c4c8a4bb3455b9d3efddc401c06e12bda818dc9))
* Implment basic PDC ([#72](https://github.com/flightstrips/FlightStrips/issues/72)) ([55010f5](https://github.com/flightstrips/FlightStrips/commit/55010f540b97bf3e84cdd5c0f25339d07f8f9184))
* Support release points ([41d964e](https://github.com/flightstrips/FlightStrips/commit/41d964eae2c18d6386b292dccfd251961b31bf4f))


### Bug Fixes

* **config:** correct sector region definitions in EKCH config ([7fea2c4](https://github.com/flightstrips/FlightStrips/commit/7fea2c45d1379bd054ad35d1e7b3aa1e98e69e7a))

## [0.3.0](https://github.com/flightstrips/FlightStrips/compare/backend/v0.2.0...backend/v0.3.0) (2025-12-26)


### Features

* global release ([33b3d8e](https://github.com/flightstrips/FlightStrips/commit/33b3d8e73cc66f18b2aaba2e47756186625feeab))

## [0.2.0](https://github.com/flightstrips/FlightStrips/compare/backend/v0.1.0...backend/v0.2.0) (2025-12-26)


### Features

* global release ([33b3d8e](https://github.com/flightstrips/FlightStrips/commit/33b3d8e73cc66f18b2aaba2e47756186625feeab))

## [0.2.0](https://github.com/flightstrips/FlightStrips/compare/backend-v0.1.0...backend-v0.2.0) (2025-12-26)


### Features

* global release ([33b3d8e](https://github.com/flightstrips/FlightStrips/commit/33b3d8e73cc66f18b2aaba2e47756186625feeab))
