# AnalysisRun·Config·입력 identity

상태: [Analysis Domain 설계 후보](README.md). 제품의 상태/해시를 변경하지 않는다.

## Aggregate가 보유할 bounded 상태

| 묶음 | 필드·의미 | 변경 가능성 |
|---|---|---|
| identity/ownership | typed AnalysisRunID·Member/Account/Book/Revision 참조, 생성 시각 | immutable. 새 Run ID는 Application에서 Snowflake 생성 능력으로 주입 |
| source | 정확한 RevisionID·ledgerContentHash·manifestHash·ReviewUnit schema·V2 supplement proof·capability | 최초 source pin 뒤 불변. private R2는 별도 prepared source 권위 필요 |
| calculation | exact AnalyticsVersionSet·canonical AnalysisConfig·각 hash, result schema/hash pair | 불변. registry current의 이름만 저장하지 않음 |
| compute input | 두 artifact의 ID/bytes/media/hash·AnalyticsInputIdentity/inputHash·protocol pin | Compute create 전 한 번 고정. locator/expiry와 구분 |
| execution | logical job/dispatch identity·현재 attempt/token/grant revision·safe failure/progress·내부 expectedVersion | 승인된 실행 전이/CAS로만 변경. 전체 attempt history는 별도 bounded page |
| result | result handle·resultHash/evidenceHash·구조 counts·publication 시각/receipt | 미공개 stage와 구분. 일회 성공 공개 뒤 불변 |

Root를 읽기 위해 전체 Metric/Relation/Membership를 로드하지 않는다. Aggregate ID·result resource ID·semantic item ID는 서로 다른 의미다.
result handle이 public resultId에 필요하더라도 생성 정책을 Root Snowflake 규칙만으로 임의 확장/재발급하지 않는다.
legacy Run/Result가 존재하는지 실제 inventory로 확인하고 원 참조/Checkpoint를 보존한다. 부재를 가정한 UUID→decimal 일괄 변환은 없다.

## 상태를 분리한다

| 상태 축 | 현재 의미 | 금지할 단순 매핑 |
|---|---|---|
| Go/public Run | PENDING, RUNNING, COMPLETED, FAILED | Compute 상태를 그대로 복사하거나 public CANCELLED 추가 |
| Compute Job/attempt | PENDING→RUNNING→COMPLETED/FAILED/CANCELLED. retryable attempt 실패가 PENDING에 남을 수 있음 | retryable attempt failure를 Run terminal FAILED로 즉시 확정 |
| MetricStatus | AVAILABLE, INSUFFICIENT_SAMPLE, MISSING_CAPABILITY, NOT_APPLICABLE | unavailable Metric을 Run/Job 실패로 변경·null을 숫자 0으로 변경 |
| FindingEligibility | ELIGIBLE, INELIGIBLE_SAMPLE, INELIGIBLE_METRIC_STATUS | ELIGIBLE을 Finding 존재/통계적 confidence로 간주 |
| staging/ACK/삭제 | 준비/검증 checkpoint, ACK delivery, 접근 차단·purge progress | public Run status/MetricStatus로 모두 합침 |

Run PENDING은 durable admission을 의미한다. Compute acceptance를 원 binding으로 확인한 뒤 RUNNING으로 기록한다.
접수 replay가 이미 terminal 상태를 반환할 수 있으므로 반드시 RUNNING 응답을 관측해야 하는 것은 아니다.
worker가 terminal을 먼저 관측했다면 acceptance/attempt 증거와 publication CAS를 복구해 처리하며 근거 없는 상태 점프를 만들지 않는다.
COMPLETED는 검증된 영속 resultId/resultHash/evidenceHash·완료 시각과 함께 원자적으로 공개된 상태다.
FAILED는 승인된 structured failure·완료 시각을 가지며 기존 성공 결과/포인터를 변경하지 않는다.
COMPLETED/FAILED Run을 retry해 다시 열지 않는다. 자동 Compute attempt retry와 새 Run 재분석/재처리는 다르다.

**취소 간극**: public Run discriminator에는 CANCELLED가 없지만 Compute에는 있다. 내부 취소 의도·현재 Guard/CAS로
새 접수/공개를 차단하고 실제 종료·purge를 확인해야 한다. 취소된 Run을 어떤 public status/failure로 노출할지는
Context 후속 계약에서 확정한다(AND-R04). 임의 FAILED code·CANCELLED enum·새 public cancel endpoint를 추가하지 않는다.
브라우저 abort/HTTP timeout은 이미 commit된 Run을 취소하지 않는다.

## 세 identity와 request key

| identity | 정본·역할 | 포함/제외 주의 |
|---|---|---|
| public request key | owner+operation namespace·semantic request의 admission/replay | 현재 권한/Guard를 다시 검증. Compute key/token/ACK ID와 혼용하지 않음 |
| analysisLogicalKey | [API](https://github.com/refinvest-dev/context/blob/f00d277681d18f03ce59e2013fc5bbe877ae3c30/docs/TRADING_REVIEW_API.md)·[Persistence](https://github.com/refinvest-dev/context/blob/f00d277681d18f03ce59e2013fc5bbe877ae3c30/docs/TRADING_REVIEW_PERSISTENCE.md)의 orchestration uniqueness | owner scope·content/manifest·exact version/config·generation. projection 이름/범위의 정합화는 후속 검토 |
| analysisInputHash | [Input identity](https://github.com/refinvest-dev/context/blob/f00d277681d18f03ce59e2013fc5bbe877ae3c30/docs/TRADING_ANALYTICS_INPUT_IDENTITY.md)의 JCS root | RevisionID와 artifact reference/bytes/hash도 포함. locator/expiry·attempt/Job/Run은 제외 |
| create/update/ACK fingerprint | [Job protocol](https://github.com/refinvest-dev/context/blob/f00d277681d18f03ce59e2013fc5bbe877ae3c30/docs/TRADING_ANALYTICS_JOB_PROTOCOL.md) | create는 grants 제외, grant-update는 두 locator/expiry 포함 exact body. ACK는 전체 binding 동일 재전송 |

같은 content/manifest라도 RevisionID/artifact reference가 다르면 inputHash가 다를 수 있다.
logical key의 owner scope/exact VersionSet projection과 source binding을 확인하지 않고 다른 Revision의 Run을 반환하거나
RevisionID를 새 hash 필드로 조용히 추가하지 않는다. public/API의 analyticsVersionSetHash와 Persistence 예시의
metricDefinitionVersionSetHash 표기 차이도 동일 canonical projection이라는 증거 없이 통일하지 않는다(AND-R05).
이 검토는 실제 중복 충돌이 이미 발생했다는 주장이 아니라 admission 구현 전 조건이다.

## Config·source 고정과 준비 경계

AnalysisConfig는 [정본](https://github.com/refinvest-dev/context/blob/f00d277681d18f03ce59e2013fc5bbe877ae3c30/docs/TRADING_ANALYTICS.md)의 모든 필수 필드를 명시한다.
반열린 UTC 기간 start<end, pinned reviewTimezone/tzdb, V1 enum·PT30M·양수 safe integer minimum을 검증한다.
기본값 resolve는 Application/버전 registry의 명시 단계다. Restore가 오늘 default/current를 채우거나 Unicode normalize,
timezone 재해석·새 threshold로 과거 결과를 보정하지 않는다. 돈/수량은 exact Decimal, 비율·duration 차이는 exact rational이다.
Go는 계산 공식/모집단·finding threshold를 재실행하지 않고 pinned config와 결과의 구조·참조·hash를 검증한다.

일반 분석은 검증된 published V2 Revision만 대상으로 한다. supplement가 없으면 422 ANALYTICS_INPUT_UNAVAILABLE이며
Run/artifact/dispatch를 만들기 전에 거절한다. V2 zero-unit은 zero supplement rows일 수 있다. count만으로 V1/V2를 판단하지 않는다.
두 immutable artifact는 content/manifest roots·원 IDs·allocated fee/PnL·stable time 근거를 보존하며 raw/snapshot으로 누락 값을 추정하지 않는다.

[후속 AUC-01](../analysis-usecases/admission.md)의 우선안은 bounded source eligibility proof→현재 Guard/멱등 admission Tx에서
Run PENDING/QUEUED+PrepareInput Dispatch와 source/config/version/policy pin commit→Worker가 Tx 밖 두 artifact 준비→
현재 claim/Guard 아래 두 artifact descriptors·inputIdentity/inputHash의 once-only binding→Compute create다.
대량 입력 준비를 HTTP request timeout과 분리하기 위해 기존 Artifact 선준비 우선안을 보완했다. 새 public stage/status는 추가하지 않는다.
PENDING의 preparation pending은 input binding absent를 명시적으로 허용한다. preparation 실패의 FAILED도 absent일 수 있다.
RUNNING/결과 공개 전에는 완전한 두 입력 binding이 필수이며 한 artifact만 있거나 빈/default hash로 준비 완료를 표시하지 않는다.
New/Restore/저장은 이 checkpoint와 binding의 조합을 검증하고 기존 bound Run을 미준비로 해석해 재bind하지 않는다.
V2 proof 부재는 계속 Run/artifact/dispatch 이전에 거절한다. zero-unit V2와 legacy 부재를 구분한다.
known replay는 원 source/config/policy/publish pin을 복구하며 준비를 새로 시작하지 않는다. failed logical key의 새 접수는 AP01 후속 정책이다.
공유/미채택 artifact와 bind commit UNKNOWN은 adoption·원 intent/fence/receipt를 확인한 뒤 cleanup한다.
grant locator/expiry는 semantic pin 밖이며 queued 교체/retry의 exact 요청 규칙을 따른다.

## 시계·generation·attempt

request timeout·Compute HTTP timeout·Go worker lease·Compute lease·retry cutoff·result/ACK expiry를 분리한다.
ANALYTICS_RETRY_V1의 3 attempts/24h cutoff와 Compute 60s lease/20s heartbeat는 현재 protocol 값이다.
이 수치를 Go Worker lease나 전체 Run hard deadline으로 복사하지 않는다. ADR-071/073은 여전히 DRAFT다.
attempt token/number·grant revision·Go claim fence·Compute lease generation·Book/Raw 삭제 proof는 다른 counter다.
retry는 semantic/artifact/version/config pin 유지·새 attempt/신선한 grants, queued grant 교체는 같은 attempt 조건을 따른다.
Read 당시 generation은 현재 접근 허용 근거가 아니다. 발행/Artifact grant/재시도는 Record의 현재 scope 권위를 다시 확인한다.
raw-only가 sourceDeletionGeneration을 포함한 불변 input pin을 Book 전체 무효화로 바꾸지는 않는다.
