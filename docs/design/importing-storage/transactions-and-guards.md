# Import Tx·Guard·잠금·멱등 복구

상태: [저장 검토](README.md)의 구현 전 후보. 실제 SQL/locking/운영 정책의 채택·경합 검증이 아니다.
Go의 Tx-bound capability 방향은 [ADR-0001](../../adr/0001-transaction-bound-capabilities.md)을 따른다.

## 작업별 원자 단위

| 단위 | 같은 실제 PostgreSQL Tx에 포함 | Tx 밖 |
|---|---|---|
| Create | 현재 parent Guard·처음 resolve한 pin·Session Insert·멱등 mapping | Snowflake 발급/외부 registry 준비; ID 발급 자체는 접수 아님 |
| Upload 최종 채택 | 현재 owner/parent/Session·generation/slot·조건 저장·mapping/후속 정리 의도 | bounded raw read/hash/encryption/Object write·verify |
| Validate/명시 Retry | 정확 입력/TTL/version/정책·새 Run/Attempt/Dispatch/audit·Session active head·mapping | Compute 제출/상태 조회·grant 전달 |
| 정상 publication | 현재 Guard/head/lease와 검증된 staging·Revision/membership/근거·Session/Run·Book pointer·ACK outbox | result 다운로드·대형 hash/사전 staging·ACK 전송 |
| 삭제 접수 | scope Guard/generation/tombstone·요청 count/checklist·control/mapping·필요 모듈 차단 | Compute cancel/부재 확인·Object/key purge |
| 정리/ACK 저장 | 현재 claim/CAS·확정 decision/checkpoint | 외부 purge/ACK 요청 |

교차 Workflow가 Tx를 열면 Record/Analysis는 동일 scope로 bind한 business capability로 참여하고 자체 commit하지 않는다.
일반 command도 자기 consumer용 작은 Tx 함수/capability를 사용한다. platform/database의 Runner/Executor가 기술 수명·pool을 소유한다.
업무 Context에서 Tx를 찾거나 module root/pgx.Tx·공통 giant UoW를 Use Case에 주입하지 않는다.
Tx 누락·종료 scope·foreign pool·중첩은 오류, pool fallback/비동기 callback DB 작업은 없다.

## writer graph와 후보 순서

기본 후보는 [15번](../../architecture/15-input-queue-guards.md)의 Account→Book→Session→Artifact(안정 ID 순서)→Run→Dispatch다.
전체 상대 순서는 [통합 IT-T01](../importing-decisions.md#it-t01--공통-잠금-우선안-정합화)을 따른다.
public request fence→검증 carrier→위 parent 순서이며 semantic claim 판정은 현재 Guard 뒤다.
key 없는 Worker는 carrier/parent부터 진입한다. staging/ACK/control row·전체 writer/unique fence는 별도 검증한다.
잠금용 ID 정렬과 원 입력의 role/canonical/hash 순서를 섞지 않는다.
초기에는 부모 scope를 직렬화하는 보수적 baseline을 검토하고, lock granularity 축소는 경합 증거 이후다.

| 참여 경로 | 확인할 순서/조건 |
|---|---|
| Create/Upload/Validate/Retry | request fence→검증 carrier/parent→현재 Guard·semantic claim·Session/head/slot·현재 raw/입력 pin |
| publication·reject/fail | 동일 parent/Session fence·현재 Run/attempt/input/result pair·dispatch lease·staging |
| raw expiry·explicit raw delete | raw 가용성/Session 실행 무효화와 Artifact lease/CAS의 역할 구분 |
| Session/상위 삭제·Analysis 발행 | 같은 Guard와 모듈 Tx·closure/count/checklist·pointer·새 child writer 모두 참여 |
| queue/ACK/cleanup claim | queue-only 짧은 claim을 commit한 뒤 별도 scope-first 검증/저장 |
| 삭제 replay/status·remediation | Root ACTIVE 대신 정당한 control 권한·기존 request/scope·checkpoint 사용 |

queue row를 잡은 claim Tx에서 parent scope를 역으로 기다리지 않는 우선안이다.
claim 성공은 업무 승인/Compute 실행 허가가 아니다. 외부 제출 전과 결과 반영 전 현재 Guard/identity를 다시 확인한다.
오래된 ticket의 Book/owner/generation을 그대로 신뢰하거나 현재 세대로 고쳐 통과시키지 않는다.
Artifact-only purge finish처럼 자기 row만 갱신하는 단계도 caller의 전체 경로와 함께 graph에 포함한다.

**source 차이**: Core Admission은 parent/Session 뒤 이전 Run lock, Publication은 parent/Session 뒤 Run/Dispatch/Stage를
잠그고 Artifact를 나중에 읽는다. 기존 Go 후보와 다르다. 부모 lock이 직렬화하는 경로·별도 retention/cleanup/control을
함께 확인하기 전에 deadlock/정합성 위반 또는 전체 안전을 단정하지 않는다.
Core source의 일반 command scope-first와 삭제 service idempotency-first는 관측 사실이다.
Go 통합 우선안은 request fence와 semantic claim 판정을 분리하며 source의 순서를 혼용하지 않는다.

## 현재성·시각·조건부 저장

Run의 immutable sourceDeletionGeneration과 현재 raw/Session/Book 차단 세대는 목적이 다르다.
raw-only 변경을 Book 전체 무효화로 확대하거나, 원 입력 세대를 현재값으로 갱신하지 않는다.
Worker는 owner/parent·Session head·Run/attempt·input/version/result pair·현재 scope·lease를 모두 결속한다.
일부 Run SQL 최적화가 전체 Aggregate graph 로드 의무를 없앨 수는 있어도 이 조건을 없애지는 못한다.
반대로 Revision/Analysis 접근·새 분석은 현재 **data lifecycle Guard**를 보며 raw 가용성/현재 raw generation과
Revision의 immutable source generation을 무조건 같게 요구하지 않는다. raw-only 뒤 보존 결과·분석을 막아서는 안 된다.
현재 source의 Session generation column을 여러 논리 scope에 어떻게 매핑할지는 전체 SQL 검증 대상이며
이 구분이 곧 새 raw generation column 도입 결정은 아니다.

조건부 저장의 **설명용 predicate**는 다음과 같다. 실행 가능한 SQL/column 확정이나 모든 writer에 같은 WHERE를 복사하라는 뜻이 아니다.

```text
owned immutable parent chain
AND current scope permits this operation
AND session.version = expectedVersion
AND activeRun/attempt/input pin match when applicable
AND generation = expectedSourceScopeGeneration
AND lease owner/token/version still current and expiry > time observed after lock
```

metadata의 의도/접수 시각은 pin하지만 lease/TTL 판단에 예전 callback 진입 시각을 재사용하지 않는다.
원본/hash 시각을 metadata 반올림으로 바꾸지 않는다. DB 시각/관측 위치는 [25번](../../architecture/25-time-values-null.md)을 따른다.
Core publication은 모든 lock 뒤 Application clock을 다시 읽고 raw retention finish는 lock 뒤 DB clock을 확인한다.
queue 일부는 caller now를 받는다. Go에선 실제 lock 대기·DB/host clock·경계 equality를 검증해 경로별 기준을 확정한다.

영향 row 0은 성공이 아니며 stale version·삭제·head/lease 상실·부재·pin mismatch를 문맥으로 분류한다.
expected version overflow·DB 제약/Restore 이상을 사용자 400/무조건 409로 숨기지 않는다.
한도/오류는 작은 consumer port 의미로 변환하고 Domain에 SQLSTATE·HTTP code를 넣지 않는다.
제약 오류/부분 DML 뒤 같은 callback에서 정상 반환하지 않는다. rollback 후 필요하면 새 Tx/현재 권위 상태로 판정한다.

## 멱등성과 UNKNOWN

현재 public request A(NUL)/B(colon) fingerprint·owner/operation/key와 canonical logical key·Dispatch/ACK identity를 분리한다.
기존 [계약 후보](../importing-contract-review.md)의 요청 동등성/미채택 정책을 저장 구현이 임의 재정의하지 않는다.
원 key mapping/resource와 처음 policy resolve를 복구에 사용한다. 새 current config/trace/ID로 hash를 다시 만들지 않는다.
raw role unique·active Session Run·successful Revision/result pair 등 logical fence도 함께 필요하다.

같은 key/다른 parent 요청도 현재 권한을 검사하고 동일 namespace의 하나로 수렴해야 한다.
claim/complete와 결과는 한 Tx이며 미완료 NULL resource_id를 0 ID·정상 replay로 보정하지 않는다.
기존 삭제 mapping/control은 Root purge 뒤에도 정본 보관/권한 아래 남는다.

known abort는 rollback/원인 보존, commit transport 불명확은 UNKNOWN이다. 새 connection SELECT 0건만으로 이전 commit 가능성을 배제하지 않는다.
동일 key/semantic payload·권위 DB의 unique/row fence와 저장 결과/Run/outbox를 확인해 committed/abort/unresolved로 해소한다.
취소된 request ctx/replica로 복구하지 않고 원래 결과·cleanup 실패를 보존한다.
DB-only retry는 명시 replay-safe 단위에만 적용하고 시도마다 새 Tx/binding/Restore·Guard 판단을 한다.
외부 Object/Compute/ACK를 포함한 전체 Use Case를 자동 반복하지 않는다.

근거: [Admission](https://github.com/refinvest-dev/core-api/blob/c5dc6dec95eadc02f6e407b0e70fcee2c583c336/tradingreview/adapter/persistence/src/main/kotlin/com/refinvest/core/tradingreview/adapter/persistence/JdbcTradingNormalizationAdmissionAdapter.kt)·[일반 Session Store](https://github.com/refinvest-dev/core-api/blob/c5dc6dec95eadc02f6e407b0e70fcee2c583c336/tradingreview/adapter/persistence/src/main/kotlin/com/refinvest/core/tradingreview/adapter/persistence/JpaTradingImportSessionStoreAdapter.kt),
[Publication](https://github.com/refinvest-dev/core-api/blob/c5dc6dec95eadc02f6e407b0e70fcee2c583c336/tradingreview/adapter/persistence/src/main/kotlin/com/refinvest/core/tradingreview/adapter/persistence/JdbcLedgerRevisionPersistenceAdapter.kt)·[Runtime claim/CAS](https://github.com/refinvest-dev/core-api/blob/c5dc6dec95eadc02f6e407b0e70fcee2c583c336/tradingreview/adapter/persistence/src/main/kotlin/com/refinvest/core/tradingreview/adapter/persistence/JdbcTradingNormalizationRuntimeAdapter.kt)·[raw retention](https://github.com/refinvest-dev/core-api/blob/c5dc6dec95eadc02f6e407b0e70fcee2c583c336/tradingreview/adapter/persistence/src/main/kotlin/com/refinvest/core/tradingreview/adapter/persistence/JdbcTradingArtifactRetentionAdapter.kt)·
[멱등 adapter](https://github.com/refinvest-dev/core-api/blob/c5dc6dec95eadc02f6e407b0e70fcee2c583c336/tradingreview/adapter/persistence/src/main/kotlin/com/refinvest/core/tradingreview/adapter/persistence/JdbcTradingIdempotencyStoreAdapter.kt). Worker 세부 counter/budget·grant protocol 카드는 후속이다.
