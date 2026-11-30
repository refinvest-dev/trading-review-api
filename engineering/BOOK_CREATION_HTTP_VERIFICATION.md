# CreateBook 전용 위임과 내부 POST 검증

[Context ADR-090](https://github.com/refinvest-dev/context/blob/d0a91535e630033ca3559d411625ca9f2836b2d2/docs/TRADING_REVIEW_CREATE_BOOK_POLICY.md)의
`POST /internal/trading-review/v1/accounts/{accountId}/books`를 [모듈의 명시 조립](../internal/modules/tradingrecord/book_create_http.go)에서 준비한다.
승인된 Member revision은 [현재 저장 트랜잭션](BOOK_CREATION_AUTHORITY_RECOVERY_VERIFICATION.md)으로 전달한다.

## 인증과 요청 경계

- TLS 1.2 이상에서 서비스 자격과 RS256 위임을 둘 다 검증한다. `aud=refinvest:trading-review:account-book:v1`, `scope=trading-review:owner:books:create`를 정확히 비교한다. `act.sub`는 서비스 주체에 묶고 `core-api`에 `CreateBookAllowed`가 명시된 경우에만 허용한다.
- 기존 compact JWT 상한 4096 bytes, `nbf=iat`, 최대 60초 수명, clock 허용 오차 5초를 사용한다. 권위 클라이언트는 Book scope를 포함한 바인딩을 검사하고 요청마다 한 번 승인 revision을 얻는다. body의 허용 필드와 별도로 Member는 승인 응답에서 결정한다.
- 요청 Account ID는 양수 int64의 정규 십진 경로다. percent escape·query·중복 header 또는 field를 거절한다. `Idempotency-Key`의 기존 문법과 대소문자를 보존한다. Account POST와 같은 최대 4 KiB JSON body 및 요청 deadline을 사용한다. 이름의 UTF-16 1~100 단위를 검사하며 timezone 원문을 업무 경로에 전달한다.

## 응답과 테스트

- 신규·재호출 `201`은 `id`, `tradingAccountId`, `venue`, `productFamily`, `positionMode`, `settlementAsset`, `reviewTimezone`, `status`, `createdAt`의 9개 필드를 반환한다. 응답 Account ID를 요청 경로와 대조한다. 시간은 저장된 UTC instant이고 레거시 timezone은 저장된 값이다.
- 오류는 `code/message/traceId/retryable`과 `no-store`를 사용한다. 확인된 커밋 미확정은 요청 deadline과 겹쳐도 `503 CREATE_BOOK_OUTCOME_UNKNOWN`와 지정 메시지를 유지한다.
- [HTTP 입력·출력 테스트](../internal/modules/tradingrecord/internal/adapter/inbound/http/bookcreate/handler_test.go)는 경로·UTF-16·strict JSON·오류 registry를 검사한다.
- [TLS·PostgreSQL 테스트](../internal/modules/tradingrecord/tests/integration/bookcreate/http_test.go)는 실제 RS256·서비스 자격, 권위 TLS fixture, Member 잠금 SQL을 지나 생성과 재호출을 검증한다. Account 생성 및 읽기 scope, 다른 actor·authority reply와 revision을 거절하고 `404/409/410/422/500`을 확인한다. 실제 `COMMIT` 응답을 숨긴 `503` 뒤 새 HTTPS 요청에서 원 ID와 한 건의 멱등 매핑을 확인한다.

[Go Main 선택과 수명](BOOK_CREATION_RUNTIME_VERIFICATION.md)과 [Core 공개 중계](https://github.com/refinvest-dev/core-api/pull/172)를 연결했다. 운영의 Auth 함수 설치·권위 operation 활성화·DB 이관은 별도다.
