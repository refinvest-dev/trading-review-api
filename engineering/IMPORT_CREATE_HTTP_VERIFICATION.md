# CreateImportSession 내부 POST 검증

[Context ADR-091](https://github.com/refinvest-dev/context/blob/dc707952681311a914a1cc5198b8bbd9cc81f01a/docs/TRADING_REVIEW_CREATE_IMPORT_HTTP_POLICY.md)의 `POST /internal/trading-review/v1/books/{bookId}/imports`는 [TradingRecord의 명시 조립](../internal/modules/tradingrecord/import_create_http.go)을 통해 제공한다.

## 요청과 응답

- TLS 서비스 자격과 `core-api`의 명시 허용, Import 전용 audience·scope의 RS256 위임을 확인한다. Core 권위 응답을 원 위임과 대조하고 Member ID와 승인 revision을 [기존 Tx 경로](IMPORT_CREATE_AUTHORITY_VIEW_VERIFICATION.md)에 전달한다.
- 본문은 권위 확인 이후 최대 8,192 bytes를 읽는다. 단일 원문 `Idempotency-Key`, canonical Book ID, 허용 JSON 필드와 optional nullable 규칙을 적용한다. `clientRequestReference`는 최대 100 Unicode scalar이며 디코딩된 값 그대로 전달한다.
- 신규 접수와 같은 키 재호출에 `201`, `Cache-Control: no-store`와 현재 `TradingImportSession`을 반환한다. 생성 commit 결과가 불명확하면 `503 CREATE_IMPORT_SESSION_OUTCOME_UNKNOWN`과 원 키·입력의 재호출 안내를 반환한다. 확정 commit 뒤 현재 Session 조회에서 발생한 권한·데이터 오류는 해당 오류로 응답한다.

## 증거와 후속 범위

- HTTP adapter 검사에서 8,192/8,193 bytes, 100/101 Unicode scalar, 단독 surrogate, 필드 중복·누락·미등록, query와 비정규 경로를 검증했다.
- 격리 PostgreSQL과 두 TLS 경계에서 Import 위임 cross-profile 거절, 권위 응답 바인딩, 저장된 `RECEIVED`와 재호출 시 현재 `VALIDATING`, Member 거절 및 중복 없는 저장을 확인했다. 실제 업무 COMMIT 응답을 유실시켜 `503` 뒤 같은 키로 원 ID를 복구했다. 승인 registry와 Core의 권위 응답은 테스트 fixture가 공급했다.
- [Core Auth 공급](https://github.com/refinvest-dev/core-api/pull/175)은 병합됐다. 일반 Go Main의 명시 활성화와 Core 공개 POST 중계, 실제 Core-Go 통합 수용, 대상 이력과 증적에 기반한 기존 Core 키 재호출은 후속이다.
