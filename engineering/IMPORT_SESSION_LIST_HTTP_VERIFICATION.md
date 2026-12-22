# Book의 ImportSession 목록 내부 GET 검증

[Context ADR-093](https://github.com/refinvest-dev/context/blob/f4481b38ed50ec0ce92a73753ece2a701fa24c7c/docs/TRADING_REVIEW_IMPORT_SESSION_LIST_POLICY.md)의
`GET /internal/trading-review/v1/books/{bookId}/imports`를 [격리 Query](IMPORT_SESSION_LIST_QUERY_VERIFICATION.md)에 연결했다.

## 요청과 응답 경계

- [모듈 조립](../internal/modules/tradingrecord/owner_admission.go)의 `NewImportSessionListHTTP`는 응답 바이트 상한을
  명시적으로 받는다. 목록 권한은 `core-api`의 `ListImportSessionsAllowed`로 별도 허용한다.
  TLS에서 받은 서비스 자격을 [admission Gate](../internal/modules/tradingrecord/internal/adapter/inbound/delegation/import_session.go)가
  Import audience, `trading-review:import:sessions:list`의 RS256 위임과 결속한다. 매 요청마다 현재 Member를 확인하고
  권위에서 확인한 Member ID로 조회한다.
- [HTTP 입력](../internal/modules/tradingrecord/importing/internal/adapter/http/importsession/list.go)은 양수 canonical int64 Book ID와
  한 번 URL decode한 page·size를 파싱한다. bare query marker, 중복·미등록 key, 잘못된 UTF-8, 비정규 숫자, 본문·압축·trailer는 거절한다.
  목록의 권위 확인과 입력 파싱은 SQL 시작 전 완료된다. 응답은 `Cache-Control: no-store`와 안전한 오류 code, trace를 사용한다.
- [응답 검증](../internal/modules/tradingrecord/importing/internal/adapter/http/importsession/list_response.go)은 Book ID, 페이지 metadata,
  항목 수, 정렬을 대조하고 단건과 같은 전체 Session DTO를 항목별로 인코딩한다. 성공 헤더 전에 페이지 envelope와 전체 DTO의
  바이트 합계를 검사한다. 넘으면 503으로 종료한다. `total`을 int64 그대로 기록하고, 검증된 항목 bytes를 순서대로 전송한다.
- 목록 handler의 in-flight 슬롯은 응답 write까지 유지한다. 이미 시작한 네트워크 write는 호스트 서버의 write deadline이 제어한다.
  헤더 전 전체 요청 예산 만료는 504, 요청 시간이 남은 권위 timeout은 503이다.
  격리 실행의 후속 [Go Main 연결](IMPORT_SESSION_LIST_RUNTIME_VERIFICATION.md)에서 명시 목록 선택을 제공한다.

## 격리 수용

[TLS·PostgreSQL 테스트](../internal/modules/tradingrecord/tests/integration/importcreate/session_list_http_test.go)에서
생성·단건·목록 scope의 교차 거절, 기본 거부 caller, 권위 응답 불일치와 Member 거절에서 Query 미호출,
strict 입력, 단건과 같은 DTO, 빈 페이지, 타인·부재 404, 소유한 비활성 부모 410, 응답 예산 초과 503과 두 deadline을 확인했다.
[HTTP 단위 테스트](../internal/modules/tradingrecord/importing/internal/adapter/http/importsession/list_test.go)에서 byte 상한 경계,
int64 정밀도와 타 Book 응답 거절, 응답 write 중의 슬롯 제한을 확인했다.

## 응답 크기와 heap 관측

[측정 테스트](../internal/modules/tradingrecord/tests/integration/importcreate/session_list_http_measurement_test.go)는
로컬 PostgreSQL과 Go TLS handler, TLS Member authority fixture를 사용한다. 큰 페이지는 ACCEPTED 100건과 각 5,000개 quality issue로 구성했다.
클라이언트는 본문을 보관하지 않고 읽고, Go 테스트 프로세스의 heap을 약 15ms 간격으로 샘플링했다. 측정용 응답 예산은 128 MiB,
요청 deadline은 60초, 동시 호출 슬롯은 2였다.

| 요청 | 응답 본문 bytes/건 | 모두 수신할 때까지 | 기준 대비 피크 heap |
|---|---:|---:|---:|
| 범위 밖 빈 페이지 1건 | 44 | 약 33ms | 약 0.5 MiB |
| 일반 Session 20개 1건 | 31,883 | 약 72ms | 약 0.7 MiB |
| 큰 Session 100개 1건 | 98,074,335 | 약 10.43초 | 약 198 MiB |
| 큰 Session 100개 2건 동시 | 98,074,335 | 약 11.47초 | 약 322 MiB |

큰 페이지의 누적 할당량은 단일 약 1.47 GiB, 두 요청 약 2.95 GiB였다. 수치는 로컬 단일 관측이며 Core decoder, 다중 인스턴스,
운영 네트워크·DB, escape 확장이 큰 payload의 최대 비용은 포함하지 않는다.
재현에는 격리 DB 환경에서 `TRADING_REVIEW_MEASURE_IMPORT_LIST=1`을 설정하고 다음을 실행한다.

```sh
go test -count=1 -v -run '^TestImportSessionListHTTPMeasurement$' ./internal/modules/tradingrecord/tests/integration/importcreate
```

Core 수신·검증·중계 메모리와 Go 비용을 함께 확인한 뒤 응답·동시성·시간 예산을 확정한다.
목록 전용 Core issuer·authority·relay와 Go Main 선택은 연결했다. 실제 HTTP 수용과 런타임 활성화는 별도 검증을 따른다.
