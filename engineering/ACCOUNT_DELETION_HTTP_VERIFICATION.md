# Account DELETE 격리 HTTP 검증

[Context 내부 위임·wire 후보](https://github.com/refinvest-dev/context/blob/9bf8b3a5eed103b19786710b3d929f0d417c804b/docs/TRADING_REVIEW_DELETE_ACCOUNT_WIRE_DRAFT.md)를
[`bootstrap.NewAccountDeletionHTTP`](../internal/bootstrap/account_deletion_http.go)에 연결했다.
이 함수는 개별 핸들러를 조립한다. 실제 Main에 등록할 때는 Context 후보 리뷰와 Core Auth의 운영 권위 준비가 필요하다.

## 요청 처리

1. `DELETE /internal/trading-review/v1/accounts/{accountId}`에서 TLS·Core 서비스 credential·RS256 위임·Account DELETE
   전용 caller 권한을 확인한다. 서버는 같은 Account/Book audience에서 `trading-review:owner:accounts:delete`만 허용한다.
   Core authority 응답을 토큰·caller·scope·checkId와 대조한다. 그 뒤 canonical 양수 int64 경로와 단일 키를 해석한다.
2. owner는 위임 sub와 현재 권위 결정에서 얻는다. PostgreSQL에서 `lock_trading_account_delete_member`로 현재 Member와
   전용 권한을 잠근 뒤, 같은 키면 원 요청을 읽는다. 새 요청일 때만 Snowflake를 업무 Tx 밖에서 할당하고 최종 Tx에
   들어가 권위·키·소유권·Account 상태를 다시 확인한다. Auth가 검증 함수를 소유하며 Go에서 실제 운영 DDL을 적용하지 않는다.
3. 성공은 기존 `DeletionRequest` 형태의 202와 `no-store`다. Account scope, 원 affected counts와 provenance,
   현재 상태와 체크포인트를 반환한다. 타인과 부재는 같은 404, 소유한 차단 Account의 새 키는 410이다.
   커밋 결과가 불명확하면 `DELETE_ACCOUNT_OUTCOME_UNKNOWN`으로 응답하고 같은 키로 원 요청을 복구한다.

## 확인 범위

[Account HTTP 검증](../internal/modules/tradingrecord/tests/integration/bookdeletion/account_http_test.go)은
TLS authority fixture, 실제 RS256 위임, 격리 PostgreSQL과 Auth 함수 fixture를 사용한다.
Book scope와 별도 caller 권한, authority 응답 결속, 정규 ID·body/query·키 입력, 소유권과 삭제 가시성,
ID 할당 중 Member revision 변경, Account 행 없는 원 영수증, 실제 COMMIT 응답 유실의 복구를 확인한다.
Book DELETE의 공통 HTTP 처리·응답 형식은 기존 테스트로 회귀 검증한다.

Core의 Account DELETE issuer·권위 설정/함수, Main 등록, Core 중계·삭제 상태 GET 호환, 실제 서비스 E2E와 운영 인계는 후속 범위다.
