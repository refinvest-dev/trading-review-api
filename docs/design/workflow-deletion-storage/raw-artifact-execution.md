# Raw-only 삭제 Worker와 실제 부재

[Raw-only 접수와 저장](raw-artifact-admission.md)에서 고정한 요청·범위를 실행한다.
[Context Normalization Runtime 계약](https://github.com/refinvest-dev/context/blob/6855a57e585841b4c7dc050d922f3fd66717ecc2/docs/TRADING_RUNTIME_DELETION.md)과
[공통 삭제 실행 규칙](execution-and-checkpoints.md)을 사용한다. Raw-only가 요구하는 원본·키·사본·정규화 실행만 검증한다.
[격리 실행 Store 검증](../../../engineering/RAW_ARTIFACT_DELETION_EXECUTION_VERIFICATION.md)에서 접수 시 정규화
작업 목록의 해시를 고정하고 현재 lease로만 결과를 저장한 범위를 확인한다.
[Compute HTTP 연동 검증](../../../engineering/RAW_ARTIFACT_DELETION_COMPUTE_VERIFICATION.md)은 Tx 밖의 기존 PUT 계약과
정확한 응답 검증·증거 저장을 연결한다.

## 실행 단계

| 단계 | 범위와 재시작 근거 |
|---|---|
| 선점 Tx | Raw-only scope의 due·비terminal 요청만 bounded batch로 선점한다. 요청별 finite lease와 기존 소유/버전 검증을 사용한다. 잡은 request row를 가진 채 부모를 역순으로 잠그지 않는다. |
| 실행 계획 Tx | 공유 Account 제어, 원 요청·보존 관계·고정 세대, 현재 claim, 고정 항목의 identity와 현재 예약을 확인한다. 해당 항목의 source/target 일치와 권한을 확인한 뒤 한정된 I/O 계획을 읽는다. 미해결 항목이 있는 작업 집합을 빈 계획으로 반환하지 않는다. |
| Tx 밖 I/O | Compute·Object·로컬 사본 정리를 원 자원과 요청 identity로 수행한다. HTTP 요청 Context 대신 Worker 수명에서 파생한 timeout을 적용한다. 결과는 완료 증거, 정상 대기, 의존성 오류를 구분한다. |
| 새 결과 저장 Tx | 현재 원 요청·세대·보존 관계·lease/version과 같은 작업 항목인지 확인한다. 현재 claim을 잃은 결과는 상태를 바꾸지 않는다. 새로운 claim 아래 같은 자원 상태를 확인해 증거를 다시 확보한다. |

기존 단계 `REQUESTED → CANCELLING_JOBS → PURGING_PRIMARY → PURGING_OBJECTS → COMPLETED`를 사용한다.
[Core 전이](https://github.com/refinvest-dev/core-api/blob/f31ac20d05bf97acbb03c0a987327d9ae63b407f/tradingreview/domain/src/main/kotlin/com/refinvest/core/tradingreview/domain/DeletionRequest.kt)는
`PURGING_PRIMARY`를 지나 객체 정리로 전이한다. Raw-only에서는 이 단계에서 원 요청·대상 tombstone과 선행 증거를 재확인하고
객체 정리로 전이하며, `PRIMARY_DATA`와 `DERIVED_RESULTS` 체크포인트를 생성하지 않는다. 단계와 component
진행을 구분하므로 primary/backup의 공개 값은 기존 `NOT_APPLICABLE`을 유지한다.

| 필수 체크포인트 | 실제로 확인할 근거 |
|---|---|
| `COMPUTE_RUNTIME` | 대상 입력에 결속된 모든 Run의 원 Run/Session/source generation과 현재 요청의 ID/generation으로 Compute `ABSENT`를 검증한다. 알려진 job ID만 조회하는 방식과 취소 접수·`404`는 부재를 대신하지 않는다. |
| `TEMPORARY_COPIES` | 캡처된 ARTIFACT, 좁은 RAW_SLOT, RUN 사본·전송 중 후보의 작업 종료와 해당 경로/스토리지 identity의 부재를 확인한다. 같은 Session의 다른 artifact가 사용하는 spool 또는 workspace 전체를 지우지 않는다. |
| `RAW_OBJECTS` | 원 blob의 storage identity·locator·incarnation에 따라 실제 삭제/부재를 확인한다. 늦은 쓰기 채택 차단과 진행 중 외부 writer의 종료를 확인한다. 식별되지 않은 locator, 이름만 일치한 빈 경로, 로그의 성공만으로는 부족하다. |
| `RAW_KEYS` | 대상 wrapped DEK·key version과 live grant 및 적용 대상의 외부 권한 철회가 확인돼야 한다. 메타데이터를 임의로 지워 DB key가 없어진 것처럼 만들지 않는다. |

목록에서 0건을 관측해도 원 목록의 완전성과 외부 작업의 재생성 차단을 입증한 경우에만 해당 component 부재로
기록한다. Analysis 또는 retained canonical 데이터는 삭제 목록에 들어가지 않는다.
현재 [Core 객체/키 상태 제약](https://github.com/refinvest-dev/core-api/blob/f31ac20d05bf97acbb03c0a987327d9ae63b407f/tradingreview/adapter/persistence/src/main/resources/db/migration/V2__trading_import_artifacts.sql)은
원본 행의 DELETED와 key/locator 제거를 함께 모델링한다. 기존 DB 형태를 유지하는 우선안은 실제 원본 부재 확인 뒤
원 Artifact metadata를 남기고 key·locator·grant 제거 및 `DELETED` 전이, `RAW_KEYS` checkpoint를 조건부 Tx로
저장하는 것이다. 전체 완료 Tx에서는 네 체크포인트, 고정 목록과 미해결/뒤늦은 작업 없음, 현재 lease/version을
다시 대조하고 `COMPLETED`와 lease 반환을 저장한다. 사고 조사·재개에 필요한 작업 항목을 앞 단계에서 지우지 않는다.

## 원격 receipt와 로컬 사본

기존 [Normalization 삭제 decoder](../../../internal/modules/tradingrecord/internal/adapter/outbound/compute/deletion/receipt.go)는
정확한 receipt를 검사하지만 현재 Book 계약 타입을 사용한다. Raw-only가 소비할 때에는 정규화 연동의 작은 내부 타입으로
공유할지 실제 시그니처를 검토한다. Raw-only가 Book Use Case나 그 공개 Facade에 의존할 필요는 없다.
Compute PUT은 job ID가 없는 응답 유실도 Run ID로 처리한다. `PENDING`은 계약에 따른 재확인 시각만 저장하고
의존성 실패 횟수를 늘리지 않는다. `ABSENT` 검증은 request ID/generation, Run/Session/source generation, 응답 상태와
타임스탬프를 포함한다. [Compute 저장 구현](https://github.com/refinvest-dev/compute-api/blob/34dd189b458e379522014b68ef0a051e771b00d8/src/refinvest/persistence/postgres/normalization_deletion.py)은
Run 잠금과 Run당 tombstone, 요청별 receipt를 사용한다. 재호출의 `verifiedAbsentAt`은 이전 검증 시각일 수 있으므로
현재 요청의 receipt 결속과 tombstone 유효 범위로 판단한다. 시각의 최신성만으로 동일 자원임을 증명하지 않는다.

Go Book의 [artifact/copy 검증](../../../engineering/BOOK_DELETION_ARTIFACT_COPY_VERIFICATION.md),
[원본/키 검증](../../../engineering/BOOK_DELETION_RAW_STORAGE.md)과 raw upload 후보 journal을 쓰기 경계의 시작점으로 삼는다.
Book 사본 계획은 Session workspace 부재를 전제로 하는 경우가 있으므로 Raw-only에 통째로 사용하지 않는다.
정리 계획의 최소 단위는 정확한 backend·자원 identity의 파일·후보·객체다. 다음 두 조건이 성립하기 전에는 공유 영역을 지우지 않는다.

1. 동일 locator에 대한 미결 adoption과 별개 artifact/retained 입력의 참조를 같은 자원 fence 아래 대조한다.
2. 예약으로 새 채택을 차단한 뒤, 이미 시작한 로컬 stream·파일 publish 또는 원격 I/O가 종료됐는지 확인한다.
   예약과 한 번의 listing만으로 쓰기가 종료됐다고 판단하지 않는다.
   늦은 작업의 자원이 발견되면 원 요청·대상 incarnation에 속하는지 확인해 미해결 증거로 기록한다.
   원 요청의 논리 count와 캡처한 범위는 유지하고, 범위 안에서 발생한 작업의 종료를 확인한 후에만 완료한다.

기존 raw retention이 같은 artifact를 선점했거나 아직 Storage I/O를 수행하는 경우, 원본 identity와 소유 작업을
대조해 끝난 효과를 재확인한다. 아직 진행 중이면 대기하고, 완료 표기만으로 서로의 lease와 checkpoint를 넘기지
않는다. 단일 Writer 전환 전 Core의 공유 삭제 Worker와 retention 실행 drain을 확인한다. Go 도입 뒤에도 명시
Raw-only와 TTL 정리·candidate recovery가 같은 대상 incarnation의 실행 권한을 경쟁할 때의 예약·인수 방식을
Storage 구현 검증에 포함한다.

## 겹치는 삭제와 증거 검증

| 순서·상태 | 실행과 완료 결정 |
|---|---|
| 상위 삭제가 먼저 차단 | 새 Raw-only 접수는 현재 Guard에 따라 거절한다. 기존 원 요청이 검증되면 권한을 확인해 원 receipt를 반환한다. 상위가 자체 범위에 포함된 삭제 의무를 처리한다. |
| Raw-only가 먼저 접수 | 상위 Session·Book·Account는 자신의 삭제 차단을 커밋하면서 기존 Raw-only의 원 요청·Account/Book/Session/Artifact 관계·필요 자원 범위를 고정한다. 하위 원 count를 상위 count에 더하지 않는다. 이미 정리된 원본 행도 미해결 작업이 있으면 의존성에서 사라지지 않는다. |
| Raw-only가 진행 중 또는 완료 | 원 요청은 상위의 ACTIVE 상태/완료를 기다리지 않고 자기 제어·lease·계획을 계속 사용한다. 상위 실행은 bit/완료 상태를 복사하는 대신 같은 자원 incarnation, 원 generation, 필요한 component 범위와 재생성 차단을 확인하고 자기 요청에 dependency proof를 남긴다. 그 전에는 필요한 원본의 locator·정리 권한이나 범위 증거를 잃는 purge와 상위 완료를 보류한다. |
| 서로 다른 artifact가 같은 Run을 사용 | 각 Raw-only 요청은 같은 immutable Run 입력을 자기 요청 ID/generation으로 Compute에 확인한다. 동일 Run tombstone을 공유해도 작업 완료 CAS는 독립이다. 다른 artifact의 원본·키·슬롯 증거는 혼용하지 않는다. |
| Raw-only terminal FAILED 또는 연결 근거 부족 | FAILED 이력은 유지한다. 운영 remediation은 정확한 원 요청과 동일 scope/generation에 결속한 새 실행이다. 상위는 실제 부재를 입증한 remediation만 해당 자원에 반영하고 미확인이면 대기 또는 자기 기한에 따라 실패한다. |

의존 방향은 상위에서 기존 Raw-only 또는 그 remediation으로 흐른다. Account가 기존 Book에 위임하는 정리에서는
Book에 연결된 Raw-only 의무를 그 Book의 증거에 포함해 상위까지 확인한다. Account 자체 Book 정리 계획이라면
Account가 직접 관계를 확인한다. 순환 대기나 동일 자원의 별도 정리 권한을 중복 발행하지 않는다.
상위 Worker의 기존 SQL은 이 의존성을 인식하지 않는다(코드 확인). 연결 방식과 검증 순서는 [상위 삭제의 Raw-only 의존성 설계](raw-artifact-parent-dependency.md)를 따른다.

## 복구와 구현 수용 순서

대기·시한·실패는 원 요청의 durable 상태로 기록한다. HTTP 중단은 진행 중인 삭제의 취소 신호로 사용하지 않는다.
lease 갱신, Worker 재시작, 원 키 재호출은 live purge 24시간의 기준 시각을 바꾸지 않는다.
외부 I/O 후 결과 저장 전 중단되면 같은 identity를 새 claim에서 확인한다. 증거 저장 또는 최종 commit이 불명확하면
같은 primary의 기존 item/decision과 현재 claim을 다시 읽어 해소한다. 이미 확정한 원 count나 다른 항목의 proof를
초기화하지 않는다. 완료/복구 뒤 제품의 삭제 control 보존 기간을 적용하며 복구되지 않은 행은 기간만으로 제거하지 않는다.
민감 locator, 키와 재개에 필요한 최소 control·감사 근거의 보관을 분리한다.

다음은 [Context 수용 기준](https://github.com/refinvest-dev/context/blob/6855a57e585841b4c7dc050d922f3fd66717ecc2/docs/TRADING_REVIEW_ACCEPTANCE.md#tr-acc-delete-003--immediate-raw-only-deletion)과
[Import 저장 수용 IST-A21](../importing-storage/review-and-acceptance.md)의 Go 실행 순서다. 이번 문서 작업에서 수행하지 않았다.

| 검증할 순서 | 통과 조건 |
|---|---|
| 접수 Store와 실제 PostgreSQL | 새 키·동일 대상 경합, 원 키의 다른 대상 409, 현재 Member 차단의 양쪽 커밋, 부모 삭제와 접수의 양쪽 순서, rollback·commit 응답 유실·원 count 보존을 확인한다. |
| 대상의 원 입력과 writer 경합 | 타 artifact·legacy pin·두 번째 Raw-only 세대, 업로드/Validate/Retry/발행/TTL과의 양쪽 커밋을 확인한다. 먼저 발행한 결과와 canonical 입력은 유지하고 늦은 결과는 발행되지 않아야 한다. |
| 부분 삭제와 재시작 | Compute 생성 응답 유실, PENDING→ABSENT, 작업 중단·만료 lease, 잘못된 receipt, 원본 또는 키 정리 부분 실패, 늦은 파일 publish와 미확인 legacy 위치를 각각 검증한다. 네 증거가 모인 경우만 완료한다. |
| 겹치는 삭제와 상태 호환 | Raw-only 선접수 후 Session/Book/Account가 관계·검증 증거를 따르도록 하고, 실패 하위와 실제 remediation·두 artifact의 Run 공유를 확인한다. 실제 Core→Go와 기존 상태 GET으로 202부터 최종 상태를 확인한다. |

첫 구현 단위는 접수에 필요한 Tx-bound Store와 기존 DB의 제약/고정 작업 목록을 격리 PostgreSQL에서 검증하는 것이다.
다음은 Worker의 claim·증거 저장, Storage/Compute 연동, 상위 삭제의 증거 소비, Core 중계와 E2E 순서로 확인한다.
ImportSession 삭제 자체의 설계·구현과 운영 활성화는 [전환 정책](https://github.com/refinvest-dev/context/blob/6855a57e585841b4c7dc050d922f3fd66717ecc2/docs/TRADING_REVIEW_DELETION_HANDOFF_POLICY.md)의
후속 범위다.
