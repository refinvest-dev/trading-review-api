# Raw-only 삭제 접수와 저장

[Context ADR-098](https://github.com/refinvest-dev/context/blob/6855a57e585841b4c7dc050d922f3fd66717ecc2/docs/TRADING_REVIEW_RAW_DELETION_POLICY.md)의
`DeleteTradingSourceArtifact`를 Go의 저장 경계에 적용한다. 공개·내부 API와 Member Authority는
[Context #107](https://github.com/refinvest-dev/context/pull/107)에서 반영됐다. 이 문서는 TradingRecord 접수 설계이며
[Worker 실행 및 겹치는 삭제](raw-artifact-execution.md)와 함께 읽는다.
[접수 Store의 격리 PostgreSQL 검증](../../../engineering/RAW_ARTIFACT_DELETION_ADMISSION_VERIFICATION.md)에서
구현과 남은 Runtime 수용 범위를 확인한다. 내부 DELETE HTTP와 Main 선택은
[별도 검증 기록](../../../engineering/RAW_ARTIFACT_DELETION_HTTP_VERIFICATION.md)을 따른다.

## 현재 구현에서 재사용할 경계

| 출처 | 채택할 기술 경계와 확인할 차이 |
|---|---|
| [Core 접수](https://github.com/refinvest-dev/core-api/blob/f31ac20d05bf97acbb03c0a987327d9ae63b407f/tradingreview/application/src/main/kotlin/com/refinvest/core/tradingreview/application/importsession/deleteartifact/DeleteTradingSourceArtifactService.kt) | 기존 owner·operation·key, 대상 ID fingerprint, ACTIVE 부모와 원본 상태, 원 artifact 하나의 수를 유지한다. 원 키 매핑이 손상됐을 때 Go는 ADR-098의 500을 적용한다. |
| [Go Book 접수](book-admission.md), [공유 Account 제어](../../../engineering/ACCOUNT_DELETION_CONTROL_VERIFICATION.md) | Member 정책 행 → namespace → 공유 Account 제어 → 부모 잠금 순서를 Raw-only에 적용한다. Account·Book의 접수·실행 경계를 그대로 확장 호출하지 않는다. |
| [Go Artifact 등록](../../../internal/modules/tradingrecord/internal/adapter/outbound/postgres/importing/artifact_registration.go), [미결 업로드 정리](../importing-storage/artifacts-publication-and-ack.md#프로세스-중단-뒤-후보-재조정) | 등록은 현재 Session 세대·version과 검증한 후보를 같은 Tx에서 대조한다. 업로드 후보의 재조정은 이미 채택된 원본과 삭제 요청의 실제 부재를 처리하는 Worker와 구분한다. |
| [Core 기존 작업 집합](https://github.com/refinvest-dev/core-api/blob/f31ac20d05bf97acbb03c0a987327d9ae63b407f/tradingreview/adapter/persistence/src/main/kotlin/com/refinvest/core/tradingreview/adapter/persistence/DeletionWorksetRows.kt) | Core는 Raw-only에서도 대상이 속한 Session의 Run과 grant를 넓게 처리한다. Go는 저장된 원 입력으로 대상 artifact 의존성을 확인하고, 별개 입력과 이미 발행된 Revision·Analysis를 보존한다. |

Raw-only 접수는 TradingRecord Application이 [ADR-0001](../../adr/0001-transaction-bound-capabilities.md)의
Tx-bound Store로 실행한다. Record 안에서 Session·Artifact·Normalization과 삭제 요청을 변경한다.
Analysis는 기존 Revision/Guard 계약으로 읽기를 계속하며 Raw-only 접수에 정리 참가자로 추가하지 않는다.
상위 삭제가 Raw-only 증거를 사용하는 단계는 상위 Use Case를 통해 연결한다.

## 잠금 순서와 결과 분기

외부 Member authority 호출은 Tx 전에 끝내고 승인된 Member와 policy revision을 접수 입력에 결속한다.
외부 I/O는 접수 Tx에서 수행하지 않는다. 신규 DeletionRequest용 Snowflake 발급이 필요하면 Tx 밖에서 준비한다.
1차 판정에서 신규가 필요하다고 판단한 경우에도 최종 Tx의 권위·키·범위를 다시 확인한다. 할당한 ID만으로 접수됐다고 보지 않는다.

```text
현재 Member 정책 행 공유 잠금과 revision 검증
  → 원 요청 키 직렬화와 기존 fingerprint / request 판정
  → 필요 시 공유 Account 제어 행
  → 필요 시 Account → Book → Session → 대상 Artifact
  → 영향 Run → attempt / Dispatch / grant
  → 원 DeletionRequest / 보존 관계 → 작업 항목과 증거
```

- **원 키가 존재.** 현재 Member 권위와 key fence 아래 보존된 owner·type·target ID·scope를 확인한다.
  같은 대상은 원 요청의 현재 `202`를 반환하며 live 부모 행을 요구하지 않는다. 다른 대상이면 그 Artifact를
  조회하기 전에 `409 IDEMPOTENCY_PAYLOAD_CONFLICT`를 반환한다. 보존 매핑 또는 request 연결 손상은
  `500 INTERNAL_ERROR`이며 동일 키 또는 대상을 새 요청에 배정하지 않는다.
- **새 키이고 원 요청이 존재.** 보존된 Account 관계로 공유 제어 행을 확보한 뒤 원 요청과 owner·target·scope를 재확인한다.
  기존 영수증의 원 상태와 count를 읽고 새 키를 그 요청에 결속한다. Root와 정상 접근 상태를 요구하지 않는다.
  `FAILED` 원 요청도 동일하게 결속하며 정리는 별도 remediation에 맡긴다.
- **새 키·새 대상.** 잠금 없는 선행 조회는 Account 제어 행을 찾기 위한 경로 탐색이다. 실제 권한은 잠금 뒤
  저장 관계와 현재 Guard에서 검증한다. 같은 대상의 원 요청을 공유 제어 행 아래 재확인해 동시 신규 접수를 하나로 모은다.
  부재·타인 소유는 같은 `404`, 검증된 소유 대상이 차단됐거나 부모가 ACTIVE가 아니면 `410`이다.
  새 요청은 삭제되지 않은 Session의 `ACTIVE` 또는 `RETENTION_SCHEDULED` artifact만 받는다.

여러 키·worker가 같은 행을 기다릴 때 잠금의 전역 순서를 보존한다. 작업 선점은 실행 row만 잡고 commit하고,
정리 계획·결과 저장은 공유 Account 제어 행부터 시작한다. 잠금이 부족해 앞 순서로 돌아가야 하면 새 Tx로 계획한다.
보존 매핑을 만료시키는 경로도 같은 키 fence와 원 요청의 관계를 존중해야 한다. 보존 기한이 끝났다는 이유로
미해결 control과 매핑의 일부만 제거하지 않는다.

저장 제약의 우선안은 기존 `trading_idempotency(owner_member_id, operation_id, request_key)`와
[Core V14 원 요청 partial unique](https://github.com/refinvest-dev/core-api/blob/f31ac20d05bf97acbb03c0a987327d9ae63b407f/tradingreview/adapter/persistence/src/main/resources/db/migration/V14__trading_deletion_execution_leases.sql)를
유지하는 것이다. 후자는 이 target type의 유일한 scope인 RAW_ONLY 원 요청에 적용된다.
새 키 결속과 새 remediation 실행의 식별자를 동일한 제약으로 취급하지 않는다. 기존 DB의 index·FK·권한과 실제
`ON CONFLICT` 후 별도 READ COMMITTED 문장에서 승자 확인을 검증한다.

## 신규 접수에서 같이 커밋할 데이터

| 묶음 | 결정과 복구에 필요한 값 |
|---|---|
| 차단과 세대 | 대상 artifact의 현재 상태·row version·원 locator를 대조해 raw 접근·reparse·grant를 막고 삭제 대기로 전이한다. 기존 Session `deletion_generation`을 잠금 아래 한 번 증가시키고 그 값을 이번 Raw-only 요청의 세대로 고정한다. Session 전체 삭제 플래그와 Book·Account 세대는 Raw-only에서 변경하지 않는다. |
| 영향 실행 | 저장된 불변 입력 pin에 대상 artifact ID가 들어 있는 NormalizationRun·attempt·Dispatch 및 원 grant를 고정한다. 해당 원본으로 진행 중인 실행을 무효화하고, 이에 의존하는 VALIDATING Session만 `PROCESSING_FAILED / SOURCE_ARTIFACT_DELETED`로 전이한다. 기존 Run과 발행 이력은 유지한다. |
| 원 요청과 집계 | `TRADING_SOURCE_ARTIFACT / RAW_ONLY`, owner, 원 요청 시각, 요청 세대, artifact 1·나머지 0과 `REQUEST_TIME_SNAPSHOT`. 원 요청·대상 tombstone·멱등 결속을 한 Tx에서 저장한다. 보존된 `LEGACY_PARTIAL`과 필드 누락은 그대로 반환한다. |
| 정리 관계와 범위 | 요청과 owner·Account·Book·Session·Artifact의 관계, 원본의 저장소 identity와 locator/incarnation, 대상 슬롯·Artifact·Run 사본과 미완료 후보, Run별 불변 source generation·attempt/Dispatch 신원, 증거를 확인할 네 component를 고정한다. |

Session의 숫자 하나를 기존 저장 형식과 호환되는 할당 지점으로 사용하되 실행 권위는
`(원 요청 ID, owner, RAW_ONLY, artifact ID, 고정 request generation)`으로 판단한다. 두 번째 artifact 삭제나 상위
삭제가 현재 Session 세대를 올려도 앞 요청의 실행 세대는 유효하다. Compute에는 각 Run의 불변
`sourceDeletionGeneration`과 삭제 요청이 고정한 세대를 각각 전달한다. 현재 값으로 덮거나 다른 scope 세대의 최댓값을
사용하는 Core Workset 방식은 전달 계약에 적용하지 않는다.

Row 집합을 같은 잠금 규약의 READ COMMITTED Tx 안에서 고정한다. Request count와 Worker 항목은 각각 저장한다.
기존 `trading_deletion_requests`, workset/object/session/runtime/dispatch/copy task·checkpoint를 재사용 검토하고,
부모 물리 행이 없어도 안전하게 비교할 owner·부모·artifact·generation 관계와 자원 증거만 필요한 범위에서 보완한다.
`trading_deletion_session_tasks`의 관계 정보만으로 Session 전체에 대한 삭제 권한이나 coverage가 생기지 않는다.
아직 검증하지 못한 legacy Run 입력 pin·locator는 현재 Session/빈 행에서 추정하지 않고 차단된 미해결 정리 범위로 보존한다.
반면 현재 소유 관계·고정 목록의 권위·필수 저장을 확인할 수 없다면 접수 Tx를 rollback한다.

## 쓰기 경합·저장 인터페이스·불명확한 커밋

| 쓰기 경로 | Raw-only와 함께 검증해야 할 조건 |
|---|---|
| Upload 등록·업로드 후보 정리 | 같은 Account/Book/Session·대상 슬롯에서 등록 version과 현재 raw 권위를 다시 확인한다. 기존 artifact와 아직 채택되지 않은 후보를 이름이나 Session 일치만으로 합치지 않는다. 늦게 완료된 I/O는 등록하지 않고 정리 증거에 연결한다. |
| Validate/Retry·Dispatch·grant·발행 | 저장한 원 입력에 대상 artifact가 있는지와 Session head·Run/lease를 같은 Guard에서 확인한다. Queue claim 뒤 원격 호출과 발행 전 현재 상태를 재검증한다. 먼저 발행한 Ledger와 이미 확정한 PERSISTED ACK는 유지한다. 늦은 결과는 기존 Disposition 계약을 사용한다. |
| TTL retention·상위 삭제·복원 | 같은 자원 incarnation의 차단과 정리 권한을 대조한다. 아래 단계의 [작업 인수와 의존성](raw-artifact-execution.md#겹치는-삭제와-증거-검증)을 따른다. Go의 접수 후 해당 데이터를 Core Worker도 계속 선점하는 구성을 사용하지 않는다. |

순수 상태 조회는 기존 deletion Reader가 owner-filtered View로 제공한다. 접수의 key 판정·잠금 Load·원자 Admit/Bind는
작은 Tx-bound Store가 제공한다. Worker용 선점, 실행계획, 증거 저장 능력은 실제 소비 단위로 도출한다.
공용 Repository에 범용 `Update`를 추가해 Admit·Complete 조건을 우회할 수 있게 하지 않는다.

`202`는 트랜잭션 커밋 뒤 응답한다. 커밋이 불명확하면 같은 primary의 key 직렬화와 원 영수증으로 새 유효 Context에서
확인한다. 잠금 없이 한 조회에서 0행이 나온 결과는 롤백 증거가 아니다. 확인되지 않으면
`503 DELETE_SOURCE_ARTIFACT_OUTCOME_UNKNOWN`을 반환한다. `409 CONCURRENT_MODIFICATION`은 롤백을 입증한
재시도 가능 경합으로 제한한다. 새 요청이나 외부 정리 전체를 자동 재시도하지 않는다.
