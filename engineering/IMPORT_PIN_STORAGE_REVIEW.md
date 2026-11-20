# Import pin 물리 저장·공급 설계 검토

기준일: 2026-11-20. Context main `61f29035bbb1547af0be4a6d98a1f99f600d4828`, Go 착수 main `40fb414e71b5672d439eee931ed432d8e7a1f8f3`,
Core `33b0b1f1089d1ec776d92ae24ef2fdc975002ac6`, Compute `113b0e20b6d660c55ac4a7f3eb00ad10eb9ac963`, integration `306f08eed5977e2a8b3ddeca06f9e36cc6611875`를 조사했다.
[출처 논리 계약](../docs/design/import-pin-provenance-storage.md) 다음의 [물리 저장/Tx](../docs/design/import-pin-physical-storage.md)와 [artifact/terms 공급](../docs/design/import-pin-artifact-supply.md) 기술 우선안이다.

## source에서 확인한 사실

| source | 확인 범위 |
|---|---|
| [Core V2](https://github.com/refinvest-dev/core-api/blob/33b0b1f1089d1ec776d92ae24ef2fdc975002ac6/tradingreview/adapter/persistence/src/main/resources/db/migration/V2__trading_import_artifacts.sql) | Session TEXT pin·owner 복합 unique·Book/owner FK. NativeOrigin 연결 없음 |
| [Core V3](https://github.com/refinvest-dev/core-api/blob/33b0b1f1089d1ec776d92ae24ef2fdc975002ac6/tradingreview/adapter/persistence/src/main/resources/db/migration/V3__trading_normalization_dispatch.sql)·[admission](https://github.com/refinvest-dev/core-api/blob/33b0b1f1089d1ec776d92ae24ef2fdc975002ac6/tradingreview/adapter/persistence/src/main/kotlin/com/refinvest/core/tradingreview/adapter/persistence/NormalizationAdmissionRows.kt) | Run의 instrument_terms_json/target pin snapshot. Create 출처를 대체하지 않음 |
| [Go Store/receipt](../internal/modules/tradingrecord/internal/adapter/outbound/postgres/importing/store.go)·[Port](../internal/modules/tradingrecord/internal/port/outbound/persistence/import_creation.go) | namespace fence→parent→Session·Insert/Complete 같은 Tx. 출처 저장/로드는 없음 |
| [Go Selection](../internal/modules/tradingrecord/internal/port/outbound/importpins/pins.go)·[조립](https://github.com/refinvest-dev/trading-review-api/blob/e0edf30a0342d70f231faae1e1660023312b2292/internal/modules/tradingrecord/import_wiring.go) | policy/Versions/raw JSON과 callback seam만 존재. 실제 승인 provider 없음 |
| [Compute model](https://github.com/refinvest-dev/compute-api/blob/113b0e20b6d660c55ac4a7f3eb00ad10eb9ac963/src/refinvest/trading_review/model.py)·[실행](https://github.com/refinvest-dev/compute-api/blob/113b0e20b6d660c55ac4a7f3eb00ad10eb9ac963/src/refinvest/application/normalization_execution.py) | actual descriptor/원 terms projection 대조 대상. 이번에 실행하지 않음 |

이는 저장소 source inventory다. 실제 DB의 신규/legacy 행·Flyway checksum/history·승인 artifact/배포 지원을 조사한 결과가 아니다.

## 구체화한 기술 우선안

- Session 종속 Origin과 검증한 metadata archive, 신규 native 표시/지연 역참조 FK 후보를 분리했다. legacy NULL은 승인이 아니다.
- Session마다 전체 승인 파일을 복제하지 않고 원 bytes를 content-addressed 보관하는 후보를 작성했다. dynamic DB registry/current 선택은 도입하지 않는다.
- command Store의 신규 준비/Insert/receipt/Complete·승자/rollback/UNKNOWN과 archive 잠금/GC 경합 조건을 연결했다.
- legacy proof는 실제 producer/원 binding inventory에 한정하고 runtime lazy 생성·원 hash/JSON/ID backfill을 금지했다.
- manifest→evidence→완성 manifest digest의 순환 commitment를 피하고, byte checksum·pin hash·Compute terms hash를 구분했다.
- 원 receipt의 읽기 metadata와 actual terms/binary 실행 가용성·원 snapshot 공급을 분리했다. IPS-A01~10은 미실행 계획이다.

기술 우선안은 적용된 DDL·보안 승인·모든 writer의 잠금 증명이 아니다. 제품 의미/정책 채택을 다시 요구하지 않으며 후보의 실제 FK/불변성/설치/복원 검증은 남아 있다.

## 선행 병합과 consumer 전파

[Context #85](https://github.com/refinvest-dev/context/pull/85)와 [Go #99](https://github.com/refinvest-dev/trading-review-api/pull/99)의 병합을 GitHub API에서 확인했다.
merge SHA는 각각 위 Context/Go 기준과 같다. 에이전트는 merge하지 않았다.

| 전파 PR | 검토 head | 실제 확인 |
|---|---|---|
| [Core #146](https://github.com/refinvest-dev/core-api/pull/146) | `57d26604dfed082a65218c89c6b66f7f92ebe42b` | 문서 2개/fixture 3개·revision marker 일치. [정확 head CI 성공](https://github.com/refinvest-dev/core-api/actions/runs/44731526870/job/136272217467) |
| [Compute #134](https://github.com/refinvest-dev/compute-api/pull/134) | `a462c75b722329652892ce561693e32e4bc0f891` | fixture 3개·revision marker 일치. 조회 시 check-run 없음; CI 성공으로 표시하지 않음 |
| [integration #63](https://github.com/refinvest-dev/integration/pull/63) | `b32ba1165001b316f4ec345eb4e13634955f689c` | fixture 3개·revision marker 일치. snapshot/smoke CI 실패 |

Context merge commit 기준 read-only `contract_sync.py plan`과 PR별 변경 파일 집합을 대조했다. bytes mode fixture 9개는 Git blob 원 bytes와 일치하고 text 문서 2개는 LF/CRLF만 정규화해 일치했다.
세 revision marker도 `61f29035bbb1547af0be4a6d98a1f99f600d4828`과 같았다. 자동 전파를 사람이 작성한 재계산 vector로 덮어쓰거나 실제 main에 apply하지 않았다.

integration의 [snapshot 검사](https://github.com/refinvest-dev/integration/actions/runs/44731542720/job/136272271919)와
[API smoke/browser 검사](https://github.com/refinvest-dev/integration/actions/runs/44731542809/job/136272272695)는 모두 Core main의 `AI_AGENT.md`·`TRADING_VERSIONING.md` 미전파로 사전 동기화 검사에서 중단됐다.
snapshot PR이 Core main에 반영되기 전 실행한 결과다. API/browser가 실제 통과했다거나 실패를 무시해도 된다는 뜻이 아니다.
Core #146·Compute #134 반영 뒤 integration #63 검사를 재실행하고 최신 tested revision/결과를 확인해야 한다. 이 Go 문서 PR의 CI는 그 통합 결과를 대신하지 않는다.

## 이번 검증과 미실행

전체 Markdown 266개·상대 링크 1817개와 변경 문서 12개의 상대 링크 364개·anchor 7개·고정 source 19개를 검사했다. fence·공백·허용 변경 범위와 환경/사용자 파일 20개의 hash 보존 검사도 통과했다.
로컬 검사/전파 대조·CI 로그는 integration의 ignored 산출물로만 보관하며 제품 정본으로 복제/커밋하지 않는다.

새 SQL/DDL·PostgreSQL 실행·schema migration·native/legacy DB inventory·provider/hasher·실제 artifact 신뢰/예산·Compute 지원·GC/전체 writer 경합·UNKNOWN·backup restore·HTTP/JWT·새 E2E는 수행하지 않았다.
기존 기술 테스트/문서 CI와 snapshot byte 일치를 새 업무 수용이나 실제 운영 인계로 해석하지 않는다.

다음은 공급 artifact의 exact schema/예산·실제 신뢰 전달과 legacy inventory/설치 증거를 구체화한 뒤 좁은 SQL 검증·격리 구현 범위를 정하는 것이다.
