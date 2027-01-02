# 큰 원장의 삭제 시간과 필요한 index

2026-12-26. 큰 Revision이 있는 Book의 삭제가 삭제 Worker의 기본 `TICK_TIMEOUT`(20초) 안에 끝나지 않아 같은 일을 반복했다. 원인과 해결에 필요한
index를 쟀다. **`trading_ledger_allocations`에 index 두 개가 필요하다.** Core migration은 2027-01-02에 V24로 작성했다([core-api#230](https://github.com/refinvest-dev/core-api/pull/230)). 삭제 code와 기본값은 바꾸지 않았다.

## 증상

[결과 크기 측정](ANALYSIS_RESULT_READ_VERIFICATION.md#측정-중에-찾은-기존-문제-큰-book의-삭제가-끝나지-않음)에서 기록 36,400개인 Book의 삭제가 11분 동안
끝나지 않았다. 요청은 `PURGING_PRIMARY`에 머물렀다. 원장 정리 Tx는 매번 20초에 취소되고 rollback됐다. 그동안 요청의 `attempt_count`는 0,
`failure_code`는 `NULL`이어서 **요청 row만 보면 반복을 알 수 없다.**

## 원인

Core V5의 `trading_ledger_allocations`에는 FK가 두 개 있고 index는 primary key `(revision_id, allocation_id)`뿐이다.

| FK | 검사하는 때 |
|---|---|
| `(revision_id, record_id)` → `trading_ledger_revision_records` | 기록을 지울 때 row마다 |
| `(revision_id, review_unit_id)` → `trading_ledger_review_units` | unit을 지울 때 row마다 |

두 검사 모두 `revision_id`로만 찾을 수 있어 row 하나마다 그 Revision의 allocation 전체를 훑는다. allocation을 먼저 지워도 같은 Tx의 지운 row를
계속 지나간다. 비용은 기록(또는 unit) 수와 allocation 수의 곱이다. 2800×4에서 `EXPLAIN (ANALYZE)`의 기록 삭제 시간은 거의 전부 첫 FK의
trigger였고(36,400회, 74~98초), 첫 index를 더하면 0.5초다.

[Core V23의 index](../docs/design/workflow-deletion-storage/import-session-execution.md#측정한-정리-비용)는 다른 table의 FK를 위한 것이며 이 측정에는 모두 있었다.
V23을 정한 측정은 이 비용을 드러내지 않았다.

## 측정

[측정 test](../internal/modules/tradingrecord/tests/integration/importcreate/ledger_deletion_measure_test.go)(opt-in)가 Compute로 만든 V2 결과를 발행하고, 실제 Book 삭제 Use Case를
시간 제한 없이 끝까지 실행했다. 표는 가장 긴 tick(원장 정리)의 시간이며 각 2회다.

| unit × allocation | 기록 | index 없음 | `record` index | 두 index |
|---|---:|---:|---:|---:|
| 2800×4 | 36,400 | 21.5초, 179.0초 | 7.7초, 8.8초 | 1.5초, 1.7초 |
| 4700×2 | 32,900 | 19.7초, 122.2초 | 6.6초, 7.5초 | 2.2초, 3.2초 |
| 137×100 | 41,237 | 31.1초, 102.9초 | 2.6초, 2.7초 | 1.7초, 1.8초 |

- index가 없으면 6회 중 5회가 20초를 넘었고 나머지는 19.7초다. 같은 모양의 두 값이 크게 다른 이유는 밝히지 않았다.
- `record` index만 있으면 unit이 많은 모양에서 남은 시간의 대부분이 `trading_ledger_review_units` 삭제(5.0~6.4초)다.
- 세 모양을 동시에 쟀다. 발행 시간은 index가 있을 때 더 길지 않았지만(index 없음 38~57초, 있음 17~32초), 다른 부하가 섞여 **index의 쓰기
  비용은 따로 재지 못했다.**
- Windows 11, 이 검증만을 위한 PostgreSQL 17(`::1:55483`, `refinvest_integration`, `fsync=off`)이다. 실제 disk에서는 더 느리다. 저장소 밖 socket
  overlay를 썼다.

## 결정

삭제 Worker를 켜기 전의 선행 조건으로 다음 index를 더한다. table을 Core Flyway V5가 만들었고 같은 성격의 V23도 Core migration이었으므로 **Core가
소유한다.** 이 저장소의 migration에는 넣지 않는다.

```sql
CREATE INDEX trading_ledger_allocations_record_idx
    ON trading_ledger_allocations(revision_id, record_id);
CREATE INDEX trading_ledger_allocations_unit_idx
    ON trading_ledger_allocations(revision_id, review_unit_id);
```

일반 `CREATE INDEX`는 만드는 동안 table 쓰기를 막는다. 운영 table의 크기를 보고 적용 방법을 정한다.

| 다른 방법 | 쓰지 않는 이유 |
|---|---|
| `TICK_TIMEOUT`·`LEASE` 늘리기 | index가 없으면 잰 값이 3분까지 늘었다. 그동안 Account·Book 잠금을 잡고, 비용은 계속 곱으로 커진다 |
| 원장 정리를 여러 Tx로 나누기 | root의 부재와 체크포인트는 함께 commit해야 한다. 이 규칙을 바꾸는 설계가 필요하고, 나눠도 검사 비용은 그대로다 |

Session과 Account 삭제도 같은 table을 같은 순서로 지우므로 같은 index가 필요하다(code로 확인했고 따로 재지는 않았다).

## 남은 것

- Core V24의 병합과 운영 적용. 운영 표의 크기는 확인하지 않았다.
- 한 삭제가 큰 Revision을 여러 개 지우는 경우. 한 Tx가 Book의 모든 Revision을, Account 삭제는 내부 Book 전체를 지운다. index가 있어도 이 크기
  하나에 1.5~3.2초이므로 여러 개면 20초를 넘을 수 있다. 재지 않았다.
- 시간 초과로 반복되는 삭제를 알리는 경보.

## 실행

| 검사 | 결과 |
|---|---|
| gofmt, `go vet`(통합 test), `internal/architecture`, 문서 링크 | 통과 |
| `bookdeletion` 전체와 `importcreate`의 삭제 test 325개(test마다 process 하나, 동시 4개) | 통과 324, 실패 0, 건너뜀 1(이 측정) |

실행 code를 바꾸지 않았으므로 나머지 test는 다시 실행하지 않았다. `go test -race`와 Linux는 미실행이다.
