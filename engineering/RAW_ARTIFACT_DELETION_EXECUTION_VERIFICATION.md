# Raw-only 삭제 실행 저장 검증

[Raw-only Worker 설계](../docs/design/workflow-deletion-storage/raw-artifact-execution.md)의 요청 선점, 취소 단계 전이,
Normalization 결과 저장, `COMPUTE_RUNTIME` 체크포인트를
[격리 실행 진입점](../internal/modules/tradingrecord/raw_artifact_deletion.go)에 연결했다.
각 메서드는 [기존 Runner](../internal/platform/database/runner.go)로 한 PostgreSQL Tx를 끝낸 뒤 결과를 반환한다.

## 선점과 재시작

- 선점은 Go가 접수한 Raw-only 원 요청 중 due 또는 기한에 도달한 비terminal 요청을 하나 고른다.
  `FOR UPDATE SKIP LOCKED`와 새 lease token을 사용한다. 이 Tx는 Account 제어 행을 잠그지 않는다.
- 전이·계획·결과·체크포인트·대기는 공유 Account 제어 행을 먼저 잠그고 원 요청·보존된 부모 관계·대상·세대·token을
  검증한다. 현재 단계와 version을 대조하고 잠금 뒤 DB 시각으로 만료를 판정한다.
- 정상 대기는 실패 횟수를 소모하지 않는다. 새 선점은 영속 단계와 같은 Run 계획을 읽고, 이전 선점의 결과는 반영되지
  않는다. 요청 시각 기준 24시간이 지났으면 유효한 lease로 `FAILED`를 기록하며 차단·원 count·정리 계획을 남긴다.
  시작 전이의 COMMIT 응답을 잃으면 같은 유효 token과 이전 version으로 이미 커밋한 전이를 확인한다.

## 정규화 작업과 체크포인트

[추가 DDL](../migrations/tradingrecord/0009_raw_deletion_normalization_inventory.sql)은 새로운 Raw-only 접수 Tx에서
부모·대상과 Run·attempt·Dispatch의 고정 identity를 요약한 저장용 SHA-256을 남긴다. 검증 시각과 같은 진행 필드는
해시에 넣지 않는다. 선점은 해시가 있는 요청만 대상으로 하고, 계획과 결과·체크포인트 저장에서 원 값을 다시 대조한다.
따라서 실제로 처음부터 Run 작업이 없었던 경우와 작업 행이 유실·변조된 경우를 구분한다.
기존 요청의 NULL 해시는 현재 행으로 소급 생성하지 않으며, 해당 요청은 정리 범위를 검증한 복구 경로에서 다룬다.

계획은 한 Run에 대해 현재 삭제 요청 ID·generation과 Run·Session·불변 source generation, 실행 가능한 시한을
반환한다. Compute Adapter가 검증한 동일 identity의 `PENDING` 또는 `ABSENT`만 해당 계획의 결과로 받는다.
`ABSENT`는 현재 lease 아래 같은 Run의 attempt 항목에 DB 검증 시각을 저장한다. `PENDING`은 다음 시도 시각을
정하고 lease를 반환한다. 비어 있는 목록은 접수 시 해시로 고정한 범위가 완전하고 legacy 미해결 항목이 없는 경우에만 통과한다.
모든 Run의 증거가 모이면 `COMPUTE_RUNTIME`과 lease 반환을 한 Tx에서 저장한다.

## 검증 범위

[실행 테스트](../internal/modules/tradingrecord/tests/integration/bookdeletion/raw_artifact_execution_test.go)를
임시 PostgreSQL 스키마에서 실행했다.

| 항목 | 확인한 결과 |
|---|---|
| 선점 | 잠긴 요청·활성 lease·작업 목록 해시가 없는 요청·다른 삭제 범위 제외 |
| lease | Account 제어 행 대기 후 만료 재검사, 새 token의 이어받기, stale 결과 거절 |
| 기한 | 정상 대기에서 재시도 횟수 보존, 24시간 후 원 scope와 차단을 남기고 실패 |
| 증거 | 같은 Run의 완료 증거 저장, 다른 세대 거절, 빈 작업과 행 유실·같은 행 수의 identity 변경 구분, legacy 불명 범위 보류 |
| 커밋 | 시작 전이 응답 유실 복구, 체크포인트 INSERT 실패 시 lease 반환과 증거 기록 전체 롤백 |

테스트는 검증된 외부 응답을 fixture로 전달한다. 실제 Compute HTTP 호출, Storage 부재·키 철회, `TEMPORARY_COPIES`·
`RAW_OBJECTS`·`RAW_KEYS` 체크포인트와 최종 완료, 상위 삭제의 증거 소비 및 Worker Main 활성화는 후속이다.
