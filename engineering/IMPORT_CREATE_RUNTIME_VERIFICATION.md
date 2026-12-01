# CreateImportSession의 Go Main 활성화와 종료

[ADR-091 내부 Import 생성 POST](IMPORT_CREATE_HTTP_VERIFICATION.md)는 Go Main의 TLS `owner-query` 모드에서 기능별 설정으로 켠다. `importCreateEnabled`와 `callers[].createImportAllowed`의 기본값은 false다.

## 활성화 설정

| 입력 | 적용 기준 |
|---|---|
| `TRADING_REVIEW_API_MODE`, `TRADING_REVIEW_OWNER_QUERY_FILE` | `owner-query`와 기존 보호 JSON을 사용한다. Import만 선택할 때 `metadataEnabled=false`로 둔다. |
| `importCreateEnabled`, `callers[].createImportAllowed` | route와 호출자 허용을 각각 선택한다. `core-api`에만 명시 권한을 부여한다. 기능을 선택하지 않은 구성의 Import 권한은 시작 오류다. |
| `snowflakeNode`, `snowflakeTimeout` | 기존 생성 기능의 노드 및 예산 계약을 적용한다. 여러 생성을 선택한 프로세스는 같은 영속 allocator를 공유한다. 노드 행은 배포 시 명시적으로 준비한다. |
| `importCreateSettings` | Import 선택에 필수다. `producerArtifactSha256`, `readerArtifactSha256`, `computeArtifactSha256`은 보호된 배포 구성으로 전달되는 독립 측정값이다. `replayProbeTimeout`은 양수이며 요청 예산 이하다. |
| `TRADING_REVIEW_IMPORT_PIN_DIRECTORY`, `TRADING_REVIEW_IMPORT_PIN_APPROVAL_FILE`, `TRADING_REVIEW_IMPORT_PIN_EXPECTED_RELEASE_SHA256`, `TRADING_REVIEW_IMPORT_PIN_PREPARE_TIMEOUT` | [기존 pin 설정](../docs/architecture/36-import-bootstrap-preparation.md) 네 항목을 같은 startup 입력 snapshot에서 읽는다. |

배포의 build 측정 근거와 pin 승인 파일은 [ADR-0005](../docs/adr/0005-protected-import-pin-installation.md) 및 [ADR-0007](../docs/adr/0007-capability-startup-and-activation.md)을 따른다. 보호 JSON의 지문과 승인 파일을 대조하며, 승인 record에서 실제 build의 값을 추정하지 않는다.

## 실행과 검증

- startup 예산 안에서 보호 설정과 pin 승인을 확인하고, 조립이 완료되면 listener를 공개한다. pin 파일과 승인 record는 준비 중 닫히고 요청에는 불변 snapshot을 사용한다. readiness는 준비된 조립과 DB를 검사하며 사용자 권위는 요청에서 확인한다.
- Import 생성은 다른 선택된 업무 경로와 Gate·Core 권위 클라이언트·동시 처리 한도를 공유한다. 종료 시 새 요청을 차단하고 진행 중인 요청이 끝난 뒤 클라이언트와 PostgreSQL pool을 정리한다.
- [일반 Main 진입점 검증](../internal/modules/tradingrecord/tests/integration/importcreate/main_runtime_test.go)은 격리 PostgreSQL과 실제 TLS에서 기본 비활성, 호출자 거절, pin 설정 누락·승인 파일 부재·build 불일치 시 listener 미공개를 확인한다. pin 파일 이동 후에도 새 `201`과 같은 키의 현재 Session을 반환하고, 실제 Snowflake 노드와 중복 없는 저장을 확인한다. Import가 권위 검사를 기다릴 때 metadata의 공유 처리 한도와 종료 중 Import 완료를 검증한다.
- 승인 파일과 Core 권위 응답은 테스트 fixture가 공급했다. Core 공개 POST 중계의 실제 Core→Go 수용, 운영 승인·DB와 Snowflake 인계, 이전 Core 키 재호출의 대상별 증거는 후속이다.

## 로컬 실행 결과

대상 테스트와 하위 항목 34개, `go vet`, API·Worker 빌드가 통과했다. Windows 전체 회귀에서는 2,125개 항목이 통과했고 기존 startup·HTTP 서버 테스트 3개가 listener 생성에서 실패했다. 재검사에서 startup은 통과했고 공통 HTTP 서버 테스트 2개는 Windows 10014로 다시 실패했다. [기존 Windows 진단](WINDOWS_LISTENER_DIAGNOSTIC.md)에도 같은 공통 서버 패키지의 재현이 기록돼 있다. 전체 필수 PostgreSQL과 race 검사는 PR의 Linux CI에서 확인한다.
