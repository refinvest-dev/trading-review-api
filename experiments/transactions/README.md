# PostgreSQL transaction spike

명시적 opaque scope와 Tx-bound capability를 실제 PostgreSQL에서 비교하는 실험이다.
현재 Runner는 production `internal/platform/database`를 test-only facade로 소비한다.
fixture의 TradingRecord/Analysis 업무 모델·DDL은 production 구현이 아니다.
fixture의 operations/records/analyses/ack_outbox는 정본 migration이나 제품 ACK protocol을 구현하지 않는다.

## 비교 범위

두 후보는 같은 `txscope.Runner`와 SQL을 공유한다. 차이는 참여 메서드에 scope를 매번 전달하는지,
조립 시 scope에 묶인 작은 capability를 전달하는지다. 독립된 두 transaction engine이나 성능 비교가 아니다.
`unit.Unit.Run`은 callback에 Record/Analysis capability만 전달하는 조립 예시다.
명시 scope의 공유 기술 타입은 실험에서만 허용하며 production contract 의존 예외를 승인하지 않는다.

| 후보 | 호출 예시 | 검토할 비용 |
|---|---|---|
| explicit scope | `records.Start(ctx, scope, key)` | 호출부·계약의 공유 기술 타입 의존 |
| bound capability | `records.Start(ctx, key)` | Tx별 binding·수명 검사와 조립 코드 |

Runner는 private Context key를 중첩/수명 검사에만 사용한다. Tx를 Context에서 찾지 않는다.
동일 callback의 Context를 전파해야 중첩을 감지한다. 새 Background Context로 시작하는 별도
transaction까지 Go type system이나 이 구현이 막는다고 주장하지 않는다.
Scope/Tx는 병렬 사용하면 안 된다. active의 atomic 검사는 driver를 동시 호출 안전하게 만들지 않는다.

## 실행

Go 1.27.3과 PostgreSQL 17을 사용한다. 모듈 의존성은 root go.mod/go.sum에 고정한다.
로컬 전용 환경에 `TRADING_REVIEW_TEST_DATABASE_URL`을 지정한 뒤 저장소 root에서 실행한다.
접속 문자열·credential을 저장소에 커밋하지 않는다.

```text
TRADING_REVIEW_TEST_DATABASE_URL=postgres://<user>:<password>@127.0.0.1:<port>/refinvest_integration?sslmode=disable
TRADING_REVIEW_REQUIRE_DB=1

go vet ./...
go test -race -count=1 -timeout=3m ./...
```

위 환경 변수 표기는 shell별 설정 구문을 생략한 설명이다. Windows race 실행에는 지원되는 C
compiler가 필요하다. CI는 Linux에서 같은 검사와 실제 PostgreSQL 테스트를 수행한다.
DB 설정이 없으면 DB 테스트는 명시적으로 skip한다. 검증/CI에는 `TRADING_REVIEW_REQUIRE_DB=1`을
함께 설정하므로 DB 미설정을 성공으로 처리하지 않는다.

## DB 안전 경계

- loopback host와 정확히 `refinvest_integration` DB만 허용하고 실제 접속 후 DB 이름을 재확인한다.
- 실행마다 무작위 `tr_tx_<24 hex>` schema를 생성하고 fixture table을 그 안에서만 사용한다.
- cleanup은 이 실행이 생성한 schema만 다시 검증해 제거한다. 기존 table/migration을 초기화하지 않는다.
- 테스트 중 강제 종료로 cleanup이 실행되지 않으면 임시 schema가 남을 수 있다. 자동으로 다른
  실행의 schema를 청소하지 않으며, 운영 DB migration으로 사용하지 않는다.

## 증거와 한계

실제 실행 결과와 미검증 항목은 [실험 보고서](../../engineering/TRANSACTION_SPIKE.md)에 기록한다.
첫 보고서 당시의 synthetic commit hook은 현재 제거했다. 실제 TCP 응답 유실·cleanup과
DB 충돌은 후속 검증을 사용하며 40003은 production classifier의 순수 unit test다.
현재 변경 범위와 환경별 결과는 [실행 기반 검증](../../engineering/RUNTIME_FOUNDATION_VERIFICATION.md)을 따른다.
기존 [트랜잭션 설계](../../docs/architecture/03-transactions.md)와 G01~G06을 대체하지 않는다.

## 장애·재시도 확장

[transport_test.go](internal/txscope/transport_test.go)는 실제 TCP socket의 transaction 응답을
숨기는 fault injection을, [dbretry](internal/dbretry/README.md)는 실제 DB 충돌과 bounded 전체
DB 단위 재시도를 검사한다. [보고서](../../engineering/TRANSACTION_RECOVERY_SPIKE.md)와
[ADR-0001](../../docs/adr/0001-transaction-bound-capabilities.md)을 함께 읽는다.
현재 40003 순수 classification unit test와 실제 transport/충돌을 구분한다. 이전 보고서의 synthetic seam 결과는 당시 증거다.
