# Raw-only 삭제 Worker 실행

`TRADING_REVIEW_WORKER_MODE=raw-artifact-deletion`을 설정한 Worker는 PostgreSQL의 기존 Go Raw-only 삭제 요청을
선점해 `COMPLETED`까지 진행한다. 정상 기동의 기본값은 standby다.
선택한 요청 하나만 처리하며 Book·Account 삭제와 같은 Worker에서 함께 실행하지 않는다.
[실행 Store](RAW_ARTIFACT_DELETION_EXECUTION_VERIFICATION.md)와 단계별 기록
([사본](RAW_ARTIFACT_DELETION_COPIES_VERIFICATION.md), [객체·키·완료](RAW_ARTIFACT_DELETION_OBJECTS_VERIFICATION.md))을
한 loop로 묶는 조립이며 새 증거 판정은 추가하지 않는다.

## 기동과 실행

- 기존 DB와 삭제 Workset·checkpoint schema, 쓰기 가능한 DB role, 단일 writer 인계가 필요하다.
  Core의 Trading Review 쓰기·정리 작업을 먼저 종료하고 로컬 저장소를 인계한다.
- [.env.example](../.env.example)의 `TRADING_REVIEW_RAW_ARTIFACT_DELETE_*`에 Core·Go raw root, Core 작업공간 root,
  Go raw root의 기존 storage ID와 Compute origin을 설정한다. `REFINVEST_INTERNAL_API_KEY`로 HTTPS Compute를 호출한다.
  Raw-only는 Revision 저장소와 Core JVM temp root를 정리하지 않으므로 이 설정을 읽지 않는다.
- 기본값은 poll 1초, Compute 요청 제한 5초, tick 제한 20초, lease 1분이며 Book 삭제와 같은 시간 관계를 검사한다.
  한 tick은 요청 하나를 선점하고 항목 또는 체크포인트가 lease를 반환하면 끝난다.
  아직 진행할 수 있는 항목이 없으면 lease를 유지한 채 끝나며 만료 뒤 다시 선점한다.
- 단계 순서는 `REQUESTED` 시작 → Compute 부재(`COMPUTE_RUNTIME`) → 임시 사본(`TEMPORARY_COPIES`) →
  `PURGING_PRIMARY`·`PURGING_OBJECTS` 전이 → 원본 부재(`RAW_OBJECTS`) → 키 철회(`RAW_KEYS`) → `COMPLETED`다.
  Raw-only는 `PRIMARY_DATA`·`DERIVED_RESULTS`를 만들지 않으므로 `PURGING_PRIMARY`는 곧바로 객체 단계로 넘어간다.
  이미 기록된 체크포인트는 각 단계가 `AlreadyRecorded`로 알려 주므로 재시작 뒤 같은 외부 호출을 반복하지 않는다.
- 요청 시각 기준 24시간을 넘긴 단계는 같은 lease로 `Defer`를 호출해 `FAILED`와 원 범위·차단을 남기고
  terminal 실행 실패로 관측한다. 그 밖의 의존성 오류는 기록 없이 lease 만료 뒤 재시도한다.
- 종료 시 신규 선점을 멈추고 진행 중 문맥을 취소한 뒤 파일·Compute·DB 자원을 닫는다.
  미확정 선점은 기존 lease 만료 후 이어받는다.
- 초기 tick 전에는 ready 503이다. 이후 최근 tick과 DB probe가 정상일 때 ready 200이다.
  lease 경합이나 기록된 기한 실패는 정상으로 보고, DB 오류·무결성 오류·커밋 결과 불명확·tick 제한 초과 시에는
  다음 정상 tick까지 ready 503이다. 관측 로그는 고정 코드만 사용한다.

## 검증 범위

[Worker Main 검증](../internal/modules/tradingrecord/tests/integration/bookdeletion/raw_artifact_worker_main_test.go)은
실제 PostgreSQL에 접수하고 TLS Compute fixture와 임시 로컬 root로 확인한다.

| 항목 | 확인한 결과 |
|---|---|
| 자동 완료 | 네 체크포인트(`COMPUTE_RUNTIME`·`TEMPORARY_COPIES`·`RAW_OBJECTS`·`RAW_KEYS`)와 `COMPLETED`, 보존된 Artifact 행의 `DELETED` 전이 |
| 파일 | 대상 원본 제거와 같은 root의 다른 파일 보존 |
| 재시작 | Compute 호출 중 중지한 Worker는 증거를 바꾸지 않고, 새 Worker가 lease 만료 뒤 같은 요청을 완료(Compute 2회 호출) |
| 기한 | 24시간을 넘긴 요청은 Compute를 호출하지 않고 `FAILED`와 `DELETION_PARTIALLY_COMPLETED`, 보존된 `DELETION_PENDING` 행을 남김 |
| 설정 | 전용 모드·키만 읽고 다른 모드의 설정은 무시하며 복수 모드·legacy root 조합 거절 |

로컬 Windows에서는 Worker 시작이 가끔 `127.0.0.1:0` listener bind 단계의 OS 오류 10014로 실패한다.
이 경우 테스트는 업무 진행 없이 시간 초과로 끝난다. Raw-only 반복 실행의 실패 2건과, 같은 방식으로 반복한
Book·Account Worker Main의 실패 3건이 모두 이 로그와 함께 발생했고 업무 단계의 실패는 없었다.
원인은 이 저장소 코드가 아니라 로컬 환경의 socket 동작으로 보이나 따로 분석하지 않았다.
Linux CI 결과는 아직 없다. 상위 삭제의 증거 소비, 실제 mount·권한, Core 중계, 운영 배포·인계와 대량 작업 검증은 별도로 남는다.
