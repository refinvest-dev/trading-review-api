# Validate 접수 HTTP·위임·Main 선택 검증

[ADR-099 접수 설계](../docs/design/import-validate-admission.md)의 구현 순서 3이다. 접수 Use Case([Use Case·Store 검증](IMPORT_VALIDATE_ADMISSION_VERIFICATION.md))
앞에 내부 HTTP, 위임 ingress, 명시 Main 선택을 붙였다. 기본은 꺼져 있다. Normalization Worker·결과 발행·Retry·Core 중계는 없다.

## 구현한 것

| 구성 | 내용 |
|---|---|
| 위임 profile | `ImportValidateProfile`. `aud=refinvest:trading-review:import:v1`, `scope=trading-review:import:validate`. 쓰기 profile이다 |
| 위임 ingress | `Gate.ValidateImportInput`. 위임·caller·현재 권위를 통과한 뒤에만 본문을 읽고, owner와 Member revision은 권위 결정에서만 채운다. decoder가 채운 값은 덮어쓴다 |
| caller 허용 | `validateImportAllowed`. `core-api`에만 줄 수 있고 capability가 없으면 설정 오류다. 다른 operation의 permission이 이를 열지 않는다 |
| HTTP | `POST …/import-sessions/{id}/validation`. 성공은 `202`와 현재 Session, `Cache-Control: no-store`. 본문은 `{}` 또는 `targetVersionSet`(객체 또는 `null`) |
| 오류 | ADR-099 표대로 매핑한다. `CONCURRENT_MODIFICATION`만 4xx 중 `retryable`이고 commit 미확정은 `VALIDATE_IMPORT_SESSION_OUTCOME_UNKNOWN`이다 |
| Use Case 변경 | `Command.Target`은 요청 JSON의 원문이다. Use Case가 `CanonicalText`로 정규화한 뒤 fingerprint와 pin 비교에 쓴다. 객체가 아니거나 정규화할 수 없는 값(부동소수 등)은 `REQUEST_INVALID`다 |
| catalog | `importpins.Provider.SupportsProfile`과 `tradingrecord.NewInstalledImportPinCatalog`. 같은 release의 resolver와 exact 지원 확인을 한 번의 로드로 함께 준다 |
| Main 선택 | owner runtime의 `importValidateEnabled`·`importValidateSettings`. 기본 `false` |

## 설정

- `importValidateSettings`는 `producerArtifactSha256`·`readerArtifactSha256`·`computeArtifactSha256`(소문자 64 hex)와
  `retryPolicyVersion`, `maxAttempts`, `maxElapsedSeconds`, `initialDelaySeconds`, `maxDelaySeconds`, `jitter`,
  `maxAcceptedPayloadBytes`를 모두 요구한다. 기본값이 없고 모르는 key·null·잘못된 타입은 시작 전에 거절한다.
- 시간은 정수 초다. 저장되는 정책의 ISO-8601 표기가 하나로 정해지게 하려는 선택이다. 값의 의미 검증(`jitter`, 상한, 순서)은
  `RetryPolicy.Validate`가 시작 시 한다.
- 이 key 이름은 **Go 쪽 임시 결정**이다. Core의 기본값(`TRADING_NORMALIZATION_RETRY_V1`, 5회, PT30M, PT2S, PT1M, `FULL_JITTER`,
  52428800)을 같은 의미로 담을 수 있게 정했고 context의 확정을 받은 것이 아니다.
- `snowflakeNode`는 받지 않는다. 접수 ID는 UUID이고 Snowflake를 발급하지 않는다.
- 같은 pin 공급을 쓰는 `importCreateSettings`와 독립이다. 둘을 함께 켜면 catalog를 각각 읽는다.

## 실행 결과

| 검사 | 결과 |
|---|---|
| 위임 단위 테스트(profile·scope 격리·caller 권한·owner/revision 출처·unknown outcome) | 통과 |
| HTTP 단위 테스트(경로·본문·key·오류 매핑·Session 불일치·deadline) | 통과 |
| Use Case 단위 테스트(target 정규화 포함) | 통과 |
| owner runtime selector 테스트(설정 누락·타입·순서·caller 허용 격리) | 통과 |
| `go build ./...`, `go vet ./...`, `internal/architecture`, `go test ./...` | 통과 |
| PostgreSQL HTTP 통합 테스트(`import_validate_http_test.go`) | 로컬은 컴파일·vet만 했다. **CI 통과(Linux, `-race`, 필수 PostgreSQL)**: PR #234. 첫 실행은 caller fixture에 선택하지 않은 Create 권한이 남아 설정 오류로 실패했고(테스트 설정 문제) 고친 뒤 통과했다 |

## 남은 일

- Core의 Member Authority가 `validateOwnerTradingImportSession` 호출을 허용하고 Auth가 Member 잠금 함수를 정의하는 일
- RetryPolicy·전달 정책 설정 key를 context에서 확정하는 일, grant 갱신 기한 해석 확인
- 실제 승인 catalog로 Main을 기동해 route를 확인하는 일(이번에는 selector 해석과 gate/handler만 확인했다)
- Core의 Run 복원 규칙 확인. Raw-only 삭제와의 두 commit 순서는 [접수 검증 기록](IMPORT_VALIDATE_ADMISSION_VERIFICATION.md#raw-only-삭제와의-commit-순서)에서 CI로 확인했다
- Normalization Worker·결과 발행·Retry·Core 중계
