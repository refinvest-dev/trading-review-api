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
  `maxAcceptedPayloadBytes`, `resultVersionPin`을 모두 요구한다. 기본값이 없고 모르는 key·null·잘못된 타입은 시작 전에 거절한다.
- `resultVersionPin`은 `resultSchemaVersion`·`resultHashSpecificationVersion` 두 key의 객체다.
  [후속](#후속-접수-결과-쌍의-설정)을 따른다.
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

## 후속: 접수 결과 쌍의 설정

[결과 V2 설계](../docs/design/normalization-worker/result-v2-supplement.md#v2-선택을-켜는-방법)의 6단계다. 지금까지 접수는 V1을 code에 고정했다.
이제 `importValidateSettings.resultVersionPin`의 쌍을 새 Run과 Dispatch에 기록한다. **설정의 배포 값은 V1이며 V2를 켠 것이 아니다.**

```json
"resultVersionPin": {
  "resultSchemaVersion": "TRADING_NORMALIZATION_RESULT_V1",
  "resultHashSpecificationVersion": "TRADING_NORMALIZATION_RESULT_HASH_V1"
}
```

- 항목이 없거나 형식이 다르면(null, 문자열, key 누락·추가, 문자열이 아닌 값) owner runtime 해석에서 거절한다.
- V1/V1·V2/V2가 아닌 쌍(빈 값, 교차 조합, 모르는 값, 대소문자 차이)은 접수 capability 조립이 거절한다. Main은 이 조립에 실패하면 시작하지 않는다.
- 저장된 Run의 쌍은 설정을 바꿔도 그대로다. 같은 key와 새 key의 재호출은 기존 Run을 반환한다.

**반영 순서.** 필수 항목이라 이 변경 전후의 설정 파일은 서로 호환되지 않는다. 이전 build는 모르는 key로, 새 build는 누락으로 거절한다.
API를 올릴 때 설정 파일을 함께 바꿔야 하며, integration의 `scripts/owner_query_import_validate_e2e.py`도 같은 시점에 고쳐야 한다.

### 실행 결과

로컬 Windows, 격리 PostgreSQL 17에서 실행했다. `-race`는 실행하지 않았다.

| 검사 | 결과 |
|---|---|
| gofmt, `go build ./cmd/...`, `go vet ./...` | 통과 |
| 설정 해석 단위 테스트(누락·형식 7가지 추가) | 통과 |
| Use Case 단위 테스트(지원하지 않는 쌍의 생성 거절 추가) | 통과 |
| PostgreSQL 통합: V2 접수 뒤 V1 설정, V1 접수 뒤 V2 설정. Run·Dispatch의 쌍, `logical_key`, 같은 key·새 key 재호출 | 통과 |
| PostgreSQL 통합: 조립의 쌍 거절 5가지 | 통과 |
| `importcreate`·`bookdeletion` 외 50개 package | 통과 |
| `importcreate`·`bookdeletion` 전체 | 나눠 실행했고 일부가 fixture·DB 접속·Worker Main 기동 단계에서 실패했다. 실패한 test는 단독 재실행에서 통과했다. Account 삭제 Worker Main test는 단독에서도 `listener` 단계 OS 10014로 실패한 실행이 있었다 |

실행하지 않은 것: 교차 조합 설정 파일로 Main process를 띄우는 확인, 설정을 V2로 둔 서비스 E2E.
