# CreateAccount 전용 위임과 내부 POST 검증

[Context ADR-089](https://github.com/refinvest-dev/context/blob/a736f4841b68305dee16600fb44e8458c3cf3e26/docs/TRADING_REVIEW_CREATE_ACCOUNT_POLICY.md)의 `POST /internal/trading-review/v1/accounts`를 [Go 모듈의 명시 조립](../internal/modules/tradingrecord/account_create_http.go)에서 준비한다. [회원 권한 재검사](ACCOUNT_CREATION_AUTHORITY_VERIFICATION.md)와 [커밋 미확정 복구](ACCOUNT_CREATION_UNKNOWN_RECOVERY_VERIFICATION.md) 경로를 재사용한다.

## 인증과 조립

- HTTPS TLS 1.2 이상에서 서로 다른 서비스 자격과 RS256 사용자 위임을 받는다. 전용 프로필은 `aud=refinvest:trading-review:account-book:v1`, `scope=trading-review:owner:accounts:create`다. `act.sub`는 서비스 주체와 일치해야 하고, 초기 caller `core-api`의 별도 `CreateAccountAllowed` 값은 기본 거부다. metadata·목록·공용 생성 scope 권한을 받지 않는다.
- 기존 서명 검사와 명시 신뢰 registry를 사용한다. 이 capability의 compact JWT 상한은 4096 bytes, 시간 규칙은 `nbf=iat`, 유효기간 최대 60초, clock 허용 오차 5초다. Core issuer와 맞물린 회귀는 연결 단계에서 확인한다.
- 닫힌 응답 schema에서 위임의 audience·scope·Member·actor·issuer·jti·exp와 token hash·checkId를 기존 권위 클라이언트가 비교한다. 요청마다 권위를 확인하고 Member와 revision을 요청에 묶는다. 조립 코드는 실제 Account 저장 Tx가 같은 Member의 revision을 검사하도록 전달한다.
- [입력 경계](../internal/modules/tradingrecord/internal/adapter/inbound/http/accountcreate/input.go)는 `Idempotency-Key` 하나와 4 KiB 이하의 JSON object를 받는다. `venue`와 `displayName`만 허용한다. UTF-16 1~100 단위, 잘못된 UTF-8·단독 surrogate·NUL 거절을 검증하고 입력의 공백과 Unicode 표기를 보존한다. DB metadata는 현재 저장값을 반환한다.
- 논리 처리 예산은 요청 context로 전파한다. 실제 Go 서버에서는 body 읽기의 socket deadline도 같은 요청 예산으로 제한한다. 배포 Main의 write timeout·연결·drain 경계는 후속 수용 대상이다.

## 응답과 실제 검증

[응답 어댑터](../internal/modules/tradingrecord/internal/adapter/inbound/http/accountcreate/response.go)는 생성과 재호출의 201에 5개 필드, 문자열 int64 ID, UTC 저장 시각을 보낸다. 오류는 `code/message/traceId/retryable`과 `no-store`를 사용한다. 알려진 모호한 커밋은 deadline 오류가 함께 있어도 `503 CREATE_ACCOUNT_OUTCOME_UNKNOWN`과 지정 메시지를 유지한다.

- [HTTP 테스트](../internal/modules/tradingrecord/internal/adapter/inbound/http/accountcreate/handler_test.go)에서 UTF-16 경계·입력 원문·중복 필드 및 헤더·응답 registry와 trace를 검사한다.
- [HTTPS/PostgreSQL 테스트](../internal/modules/tradingrecord/tests/integration/accountcreate/http_test.go)는 실제 Go RS256 검증, TLS 권위 fixture, Tx-bound Auth SQL, Account/멱등 매핑까지 실행한다. 다른 audience/actor/scope·읽기 허용만 있는 caller·다른 권위 응답과 revision 거절, ACTIVE/ARCHIVED의 201, 409·삭제 우선 410·손상 매핑 500을 검증한다.
- 실제 PostgreSQL 커밋 성공 응답을 Go driver에서 숨기고 HTTPS 503의 코드·고정 메시지·trace를 검사한다. 새 HTTPS 호출에서 같은 키·입력으로 원 ID와 한 개의 매핑을 확인한다.

Core issuer·현재 authority의 생성 operation 허용·Core 공개 POST 중계, Go Main의 경로 선택, 운영 ID/DB 인계는 다음 단계다. TLS 권위의 상대 서비스는 테스트 fixture다.
