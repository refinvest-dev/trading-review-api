# ImportSession 목록의 Go Main 연결

ADR-093의 내부 목록 GET을 기존 `owner-query` TLS 런타임에서 명시적으로 선택한다.
[목록의 격리 HTTP 검증](IMPORT_SESSION_LIST_HTTP_VERIFICATION.md)에서 준비한 handler와 조회를
같은 [Main 조립](../internal/bootstrap/owner_admission.go)에 올린다.

| 보호된 런타임 JSON | 의미 |
|---|---|
| `importSessionListEnabled` | 목록 선택. 필드가 없으면 비활성 |
| `importSessionListResponseBytes` | 목록 선택 시 필수. 양의 정수이며 최대 128 MiB |
| `callers[].listImportSessionsAllowed` | `core-api`에 목록 operation을 명시 부여. 기본 거부 |

기존 파일은 그대로 읽힌다. 목록을 선택했을 때만 바이트 예산을 허용하고, 목록을 선택하지 않은 caller grant나
Core 이외의 caller에 대한 목록 grant는 startup에서 거절한다. 목록만 사용하는 경우 `metadataEnabled: false`로 설정한다.
기존 공통 `requestTimeout`, `authorityTimeout`, `maxInFlight`와 listener의 `TRADING_REVIEW_WRITE_TIMEOUT`이 적용된다.
비활성화 상태에는 새 route가 열리지 않는다.

거래 모듈이 목록 read와 response 예산을 결합하며 Main 조립은 기존 authority client와 admission Gate를 함께 사용한다.
목록 handler의 슬롯은 응답 write까지 유지한다. Main 종료는 handler join 뒤에 authority와 PostgreSQL pool을 정리한다.
Core의 별도 바이트 상한은 Go 페이지 예산 이상이어야 한다. 보호된 Core 임시 디렉터리, 요청 수명과 동시성은
실제 양쪽 Main을 포함한 계측 후 운영값으로 정한다. [Core 공개 중계](https://github.com/refinvest-dev/core-api/blob/d96a523e1dedaa213aa2ab0356645ce9e4f5a520/engineering/IMPORT_SESSION_LIST_CORE_RELAY.md)

[런타임 시험](../internal/bootstrap/import_session_list_runtime_test.go)은 기존 JSON, 목록 단독 선택,
별도 caller grant, 잘못된 바이트·권한을 검증한다. 목록 단독 조립에서 다른 route가 없으며
인증 정보가 없는 요청은 authority 호출 전에 끝난다. 브라우저 공개 경로의 대용량 응답 및 취소·종료 증거는
integration 실행에서 확인한다.
