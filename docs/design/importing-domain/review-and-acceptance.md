# Source 차이·수정 후보·수용 계획

상태: **source 검토 + 미실행 계획**. [전체 카드](README.md)의 정본/구현/권장안 구분을 따른다.
Core source는 검토 근거이며 Go로 기계적으로 복사할 요구사항이 아니다. 아래 사실은 실제 API/DB/장애 실험 결과가 아니다.

## Source와 Go 검토 결과

| ID | 현재 source 관측 | Go 우선안/남은 결정 |
|---|---|---|
| IMP-R01 | Session이 artifact list·현재 Run을 보관, Run은 Entity지만 persistence가 별도 row update | Session 변경 권위 + 작은 bound capability. 무제한 이력 적재/자유로운 Run setter 없음, 전체 writer/Guard 검증 필요 |
| IMP-R02 | Session create는 full Book·VersionSet JSON 비공백, identity는 fromWireValue/toWireValue·map 중심 | 필요한 부모 값·typed pin/순수 검증 우선, transport DTO/JSON string을 Domain API로 그대로 복제하지 않음. 실패 시점/API 의미는 후속 카드 |
| IMP-R03 | Run Restore가 legacy null inputIdentity/deliveryPolicy를 허용, 결과 쌍 기본 V1 인자 존재 | 이력 복원과 신규/재실행 gate 분리. 누락 pin을 임의 현재 config/default로 채워 성공시키지 않음 |
| IMP-R04 | Domain에 require/nullable 실패와 Application safe failure 변환·JDBC CAS가 섞임 | 예상 전이 오류는 error, Restore 저장 이상을 400으로 노출하지 않음. stale/부재/CAS miss를 같은 의미로 뭉개지 않음 |
| IMP-R05 | upload는 promotion 후 DB 등록/cleanup, 요청 fingerprint에는 hash 외 size/type/dialect도 포함 | 같은 Tx처럼 이식하지 않음. artifact identity와 공개 요청 동등성·replay/orphan/UNKNOWN·slot 불변을 후속 카드에서 대조 |
| IMP-R06 | upload는 filename을 nonblank basename으로 검사하지만 새 artifact 등록은 filename=null | API 설명은 선택 metadata지만 OpenAPI는 필수인 차이를 [IUC-R01](../importing-usecases/review-and-acceptance.md)에서 추가 확인. Context 정합화 후 Go 필수성/보관 정책 결정 |
| IMP-R07 | artifact size 50 MiB 고정, terminal raw expiry는 Domain 상수 초로 계산 | 공개 upload 상한과 runtime result limit 분리. 지원 policy별 순수 expiry 규칙, pin 없는 Restore에 기본 policy 금지 |
| IMP-R08 | 명시 Retry factory가 instrument terms는 이전 pin을 쓰고 retry/delivery 설정은 현재 settings에서 가져옴 | 계산/결과 pin 유지, 새 Run에 허용할 policy 선택·감사/사용자 의미를 Use Case 리뷰에서 확정. 한 Run/job 내부 pin 변경과 구분 |
| IMP-R09 | Run row 상태는 여러 runtime SQL에서 변경되며 job 실패 retry가 DISPATCH_PENDING을 다시 씀 | 정본 자동 retry 전이·counter/elapsed budget을 대조하고 Session active binding·lease/CAS·terminal 불변을 소비자별 명시 |
| IMP-R10 | Core canonicalizer UTF-16 정렬/문자 escape 구현, Compute identity는 frozen 모델·별도 hash 계산 | Go private typed pin·정확한 canonical/hash 순수 서비스 + wire adapter, 고정 oracle 독립 검증. 일반 JSON marshal로 대체 금지 |

R02/R06/R08/R09는 source 차이를 근거로 한 **수정/확정 후보**다. 새로운 필드·enum·오류·정책·런타임 경로를 채택하지 않는다.
특히 저장/권한은 Domain constructor만으로 보장되지 않는다. 기존 Core WorkerLifecycle은 호출자의 Session lock/짧은 Tx를
전제로 current Run/generation과 lease를 확인한다. SQL만 보고 모든 기존 경로가 안전하거나 위반이라고 단정하지 않는다.
필요 writer/lock graph와 실제 경합 테스트는 저장 카드에서 연결해야 한다.

### 근거 source

- Domain:
  [TradingImportSession](https://github.com/refinvest-dev/core-api/blob/8a537fa03ecd4ff14f2348acb6ff5a2c0a6e63c2/tradingreview/domain/src/main/kotlin/com/refinvest/core/tradingreview/domain/TradingImportSession.kt),
  [SourceArtifact](https://github.com/refinvest-dev/core-api/blob/8a537fa03ecd4ff14f2348acb6ff5a2c0a6e63c2/tradingreview/domain/src/main/kotlin/com/refinvest/core/tradingreview/domain/importsession/TradingSourceArtifact.kt),
  [NormalizationRun](https://github.com/refinvest-dev/core-api/blob/8a537fa03ecd4ff14f2348acb6ff5a2c0a6e63c2/tradingreview/domain/src/main/kotlin/com/refinvest/core/tradingreview/domain/importsession/NormalizationRun.kt).
- [identity VO](https://github.com/refinvest-dev/core-api/blob/8a537fa03ecd4ff14f2348acb6ff5a2c0a6e63c2/tradingreview/domain/src/main/kotlin/com/refinvest/core/tradingreview/domain/valueobject/NormalizationInputIdentity.kt),
  [canonicalizer](https://github.com/refinvest-dev/core-api/blob/8a537fa03ecd4ff14f2348acb6ff5a2c0a6e63c2/tradingreview/domain/src/main/kotlin/com/refinvest/core/tradingreview/domain/service/NormalizationInputCanonicalizer.kt).
- [upload](https://github.com/refinvest-dev/core-api/blob/8a537fa03ecd4ff14f2348acb6ff5a2c0a6e63c2/tradingreview/application/src/main/kotlin/com/refinvest/core/tradingreview/application/importsession/upload/UploadTradingImportArtifactService.kt),
  [admission factory](https://github.com/refinvest-dev/core-api/blob/8a537fa03ecd4ff14f2348acb6ff5a2c0a6e63c2/tradingreview/application/src/main/kotlin/com/refinvest/core/tradingreview/application/normalization/NormalizationAdmissionFactory.kt),
  [WorkerLifecycle](https://github.com/refinvest-dev/core-api/blob/8a537fa03ecd4ff14f2348acb6ff5a2c0a6e63c2/tradingreview/application/src/main/kotlin/com/refinvest/core/tradingreview/application/normalization/NormalizationWorkerLifecycle.kt).
- [runtime SQL](https://github.com/refinvest-dev/core-api/blob/8a537fa03ecd4ff14f2348acb6ff5a2c0a6e63c2/tradingreview/adapter/persistence/src/main/kotlin/com/refinvest/core/tradingreview/adapter/persistence/JdbcTradingNormalizationRuntimeAdapter.kt),
  [raw retention SQL](https://github.com/refinvest-dev/core-api/blob/8a537fa03ecd4ff14f2348acb6ff5a2c0a6e63c2/tradingreview/adapter/persistence/src/main/kotlin/com/refinvest/core/tradingreview/adapter/persistence/JdbcTradingArtifactRetentionAdapter.kt),
  [Compute identity](https://github.com/refinvest-dev/compute-api/blob/113b0e20b6d660c55ac4a7f3eb00ad10eb9ac963/src/refinvest/contracts/normalization/identity.py).

## 미실행 수용 계획

아래 IMP-D01~D20은 새 **미실행 로컬 계획**이며 Context Scenario ID를 추가/대체한 것이 아니다.
정본의 [Import orchestration](https://github.com/refinvest-dev/context/blob/8351e18e83c981d0199d14c74b165233ce82bd21/docs/TRADING_REVIEW_ACCEPTANCE.md) TR-ACC-IMPORT-ORCH-001~018 및
Lifecycle/삭제 사례의 원래 뜻을 유지하고 실제 소비자/SQL/API에 연결한다. 카드 작성이나 정적 vector 검사는 실행 증거가 아니다.

| ID | 검증할 조건 | 기대 assertion |
|---|---|---|
| IMP-D01 | foreign Entity/중복 ID·role·세 번째 artifact·foreign current Run | Root 소속/상한·binding 거절, 원 Snapshot 무변경 |
| IMP-D02 | New와 Restore·legacy absent pin/nullable·권한 projection | 신규 필수값 검증·원 이력 보존·임의 V1/ACTIVE/time 보정 없음·조회가 실행 허용 아님 |
| IMP-D03 | preflight 뒤 부모 삭제·generation/owner 변경 | 최종 Tx의 current Guard로 거절, 객체의 canUpload만으로 우회 없음 |
| IMP-D04 | Storage/암호화/검증 실패·DB rollback/UNKNOWN·crash | incomplete slot 미등록·기존 object 보호·bounded orphan cleanup 재개, DB miss만으로 삭제/rollback 단정 없음 |
| IMP-D05 | 같은 role/hash·다른 filename replay / descriptor·hash 변경 | 승인된 요청 동등성과 artifact identity 구분·영속 중복 없음, 내용 conflict·기존 pin 불변 |
| IMP-D06 | artifact 0/1개·두 번째 업로드·명시 Validate | 두 role 전 실행 없음·두 번째 업로드도 자동 Run 없음·admission 원자성 |
| IMP-D07 | grant/expiry/크기와 결과 쌍·generation 변경 | 각 identity/hash 영역 구분·원 계산 hash 보존·immutable create conflict 정확 |
| IMP-D08 | 중복 JSON key·unknown field/role·손상 Unicode | 최초 wire decode에서 거절, 대체된 값으로 canonical hash 성공 처리 없음 |
| IMP-D09 | 고정 oracle·UTF-16 key order·문자 escape·Session VersionSet analytics | 독립 canonical bytes/hash 일치·정확한 normalization projection·출력 pin 추가 없음 |
| IMP-D10 | Compute create UNKNOWN/timeout·재시작·grant renewal | 같은 create key/job 재조회, grant/token 변경은 승인 CAS·새 job 추측 생성 없음 |
| IMP-D11 | 자동 retry와 명시 Retry·terminal/expired raw | 전자는 같은 Run pin, 후자는 허용된 새 Run/retryOf·계산 pin 보존·원 terminal 불변 |
| IMP-D12 | stale attempt/lease·worker 재시작·counter/elapsed | 최종 CAS 거절·실제 budget 보존·Root binding 우회/임의 attempt 리셋 없음 |
| IMP-D13 | oversized/EOF/bytes hash·parser 제한·큰 결과 | bounded protected 수신·bytes 검증 전 parse/staging 없음·전체 heap 적재 없음 |
| IMP-D14 | source rejection과 count/hash/reference 무결성 실패 | REJECTED와 PROCESSING_FAILED 구분·Revision/PERSISTED ACK 없음·가짜 quality 0 없음 |
| IMP-D15 | publication 중 DB 실패·동일 결과·V2 supplement | 전체 publication 원자성·중복 Revision 없음·검증된 보충 입력 1:1 불변 보존 |
| IMP-D16 | commit 뒤 ACK 실패/성공 직후 crash | 동일 identity/disposition ACK만 재전송·terminal Run/결과 재발행 없음 |
| IMP-D17 | raw expiry 직전/등호·늦은 publication·terminal clock 적용 | expired raw 재활성/임의 TTL 연장 없음, 정본 terminal anchor와 retry 연장을 구분 |
| IMP-D18 | raw-only/Session/Book 삭제·늦은 결과·이전 attempt | 올바른 scope/generation·기존 공개 결과 보존 범위·삭제 stale 외 무조건 ACK 없음 |
| IMP-D19 | object만/DEK만 삭제·실제 잔존·실패/remediation | verified absence 전 DELETED 금지·locator/증거/차단 보존·ACTIVE 복귀 없음 |
| IMP-D20 | Snapshot/getter의 중첩 map/slice/[]byte 수정·실패 전이/rollback | alias로 pin/원 객체 변경 없음·private validate·안전 error 경로·재시도 재조회 |

## 다음 상세화

CreateSession/UploadArtifact/Validate/Retry와 Get/List/Quality·raw 삭제의 C/Q·Result·actor/current Guard·
멱등성·Tx/Storage cleanup·실패/취소 기준을 카드로 정리한다. 기존 public surface를 먼저 매핑하고 새로운 내부 wire는
Context 정본에서 리뷰한다. 이번 Domain 카드가 그 Use Case/DTO/Store/Worker 구현의 완료 또는 승인이라는 뜻은 아니다.
