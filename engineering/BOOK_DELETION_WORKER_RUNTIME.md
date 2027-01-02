# Book 삭제 Worker 실행

`TRADING_REVIEW_WORKER_MODE=book-deletion`을 설정한 Worker는 PostgreSQL의 기존 Go Book 삭제 요청을
선점해 [완료 판정](BOOK_DELETION_COMPLETION.md)까지 진행한다. 정상 기동의 기본값은 standby다.
현재 지원 범위는 Analysis·재처리 Run이 없는 Book과 인계받은 Core·Go 로컬 저장소다.
후속(2026-12-24): Analysis Run은 결과가 없는 상태까지 지원한다. `TRADING_REVIEW_BOOK_DELETE_ANALYSIS_INPUT_ROOT`와 분석 migration이 필수이며
[U4 기록](ANALYSIS_RUNTIME_DELETION_VERIFICATION.md)을 따른다(Account·ImportSession 삭제 Worker도 같다).

Go API Main은 `owner-query` TLS 설정에서 `bookDeleteEnabled`를 명시한 경우 내부 Book DELETE를 제공한다.
`core-api` caller에 `deleteBookAllowed`, 새 삭제 요청을 위해 기존 Snowflake node와 timeout 설정이 필요하다.
같은 Gate가 서비스 자격·위임·현재 Member authority를 확인하며, 삭제 ingress 자체에는 Compute 연결이 필요하지 않다.

## 기동과 실행

- 기존 DB와 삭제 Workset/catalog schema, 쓰기 가능한 DB role, 단일 writer 인계가 필요하다.
  Core의 Trading Review 쓰기·정리 작업과 legacy spool writer를 먼저 종료하고 로컬 저장소를 인계한다.
- [.env.example](../.env.example)의 절대 경로에 Core·Go raw root, Core 작업공간·Revision 저장소,
  쉼표로 구분한 전체 Core JVM temp root 목록을 설정한다. Go raw root의 기존 storage ID를 사용한다.
  `REFINVEST_INTERNAL_API_KEY`로 HTTPS Compute를 호출한다. 선택한 CA 파일을 지정하면 그 CA를 사용하며
  생략하면 시스템 trust store를 사용한다.
- 기본값은 poll 1초, Compute 요청 제한 5초, tick 제한 20초, lease 1분이다.
  큰 Revision을 이 안에 정리하려면 [`trading_ledger_allocations`의 index 두 개](LEDGER_DELETION_SIZE_VERIFICATION.md#결정)가 먼저 있어야 한다. Core V24([core-api#230](https://github.com/refinvest-dev/core-api/pull/230))가 만들며 운영 적용은 확인하지 않았다.
  한 tick은 요청 하나를 선점하고 항목 또는 체크포인트가 lease를 반환하면 끝난다.
  Compute 대기나 정리 지연에도 다음 실행 시각은 PostgreSQL이 결정한다.
  아직 진행할 수 있는 항목이 없으면 현재 lease 만료 후 다시 시도한다.
  업로드 후보 정리가 필요하면 같은 저장소를 사용하는 별도 [raw upload 복구 Worker](../docs/architecture/16-runtime-foundation.md#raw-upload-recovery-worker)가 처리한다.
- 종료 시 신규 선점을 멈추고 진행 중 문맥을 취소한다. loop가 종료된 뒤 파일·Compute·DB 자원을 닫는다.
  미확정 선점은 기존 lease 만료 후 이어받는다. 기한·재시도 횟수·체크포인트는 기존 요청 데이터를 사용한다.
- 초기 tick 전에는 ready 503이다. 이후 최근 tick과 DB probe가 정상일 때 ready 200을 반환한다.
  경합으로 lease를 잃거나 기존 정책으로 업무 재시도·실패를 기록한 경우 Worker poll은 정상으로 본다.
  DB 오류·무결성 오류·커밋 결과 불명확·tick 제한 초과 시에는 다음 정상 tick까지 ready 503이다.
  관측 로그는 고정 코드만 사용한다.

## 검증 범위

[Worker Main 검증](../internal/modules/tradingrecord/tests/integration/bookdeletion/worker_main_test.go)은
실제 PostgreSQL에 접수하고, TLS Compute fixture와 로컬 파일을 사용해 자동 완료를 확인한다.
Compute 호출 도중 중지한 Worker는 lease 만료 후 같은 요청을 완료한다. Compute 체크포인트가 저장된 뒤
재시작하면 Compute를 다시 호출하지 않고 후속 정리를 진행한다. 대상 파일의 부재와 다른 파일의 보존을 확인한다.
Primary 정리 후 살아 있던 ACK가 전송 완료되어도 Object 단계가 진행된다.
운영 배포·Core 중단 및 인계, 실제 Compute/Web 전체 경로, 대량 작업 검증은 별도로 남는다.
