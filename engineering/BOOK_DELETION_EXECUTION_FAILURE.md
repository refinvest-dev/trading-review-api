# Book 삭제의 재시도와 기한 초과

`DELETION_EXECUTION_V1`의 Compute 의존성 실패를 Book의 `CANCELLING_JOBS` 단계에 연결한다.
기존 Core가 사용하는 실행 정책과 24시간 live purge 기한을 적용한다.
[실행 설계](../docs/design/workflow-deletion-storage/execution-and-checkpoints.md) ·
[ADR-061/063 계약](https://github.com/refinvest-dev/context/blob/242777a5a4b5586105a909d0f0b9b5948caae85/docs/TRADING_RUNTIME_DELETION.md)

| 사건 | 기존 PostgreSQL 요청에 저장하는 결과 |
| --- | --- |
| Compute `PENDING` | Compute가 지정한 간격 뒤에 재실행한다. 실패 횟수는 그대로 둔다. |
| 의존성 실패 1~4회 | 5·10·20·40초의 backoff와 실패 횟수, 안전 오류 코드를 기록한다. |
| 의존성 실패 5회 | 같은 원 요청을 terminal `FAILED`로 저장한다. |
| 원 접수 후 24시간 경과 | 현재 요청을 `FAILED`로 저장한다. 기존 실패 횟수는 그대로 둔다. |
| 호출자 취소, lease 상실 | 진행과 실패 횟수 기록을 건너뛴다. 다음 선점은 기존 lease의 만료에 따른다. |

Compute 연결·응답 실패, 응답 identity 오류, 의존성 timeout은 실패 횟수에 반영한다. 기한 판단은 잠금 이후
PostgreSQL 시각과 원 `requested_at`을 사용한다. `PENDING`과 backoff의 다음 실행 시각은 원 기한을 상한으로 사용하며,
기한이 지나면 이전 실행 예약 시각과 관계없이 선점 대상에 포함된다.

의존성 실패와 만료 저장은 Account → Book → 삭제 요청 순서로 잠근 뒤 같은 lease·version·tombstone 아래에서 결정한다.
실패 상태, `DELETION_PARTIALLY_COMPLETED`, version과 lease 반환을 같은 Tx에 저장한다.
기존 Book 차단과 증거는 보존한다. 호출자가 받는 `ExecutionFailure`는 커밋을 확인한 결과다.
COMMIT 결과가 불명확하면 기존 UNKNOWN 계약을 사용한다.

## 검증과 적용 범위

격리 PostgreSQL에서 503 재시도와 다섯 번째 실패, 정해진 재실행 시각, 실제 접수에서 24시간을 넘긴 경우의
원 키 재호출, 기한을 넘긴 `ABSENT` 거절, `PENDING`의 기한 상한, 호출자 취소를 검증한다.
[PostgreSQL 통합 테스트](../internal/modules/tradingrecord/tests/integration/bookdeletion/execution_failure_test.go)

이번 연결은 live Account·Book 아래의 시작 및 정규화 취소 단계다. 물리 Book 제거 뒤 제어권, 다른 정리 단계,
새 remediation과 Worker Main 스케줄링은 후속 범위다.
