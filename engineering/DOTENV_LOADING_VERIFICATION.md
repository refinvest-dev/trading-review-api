# .env 설정 로딩 검증

조사/구현 기준: 2026-11-08, base Go main `e9e28569fce3f73236b939acee5bb975820d8f1c`.
이 작업은 첫 쓰기 기반 중 설정 로딩 단위다. 업무 Aggregate/Store·Snowflake·인증·이관 구현 완료를 뜻하지 않는다.

## 구현

- [config loader](../internal/platform/config/dotenv.go): optional 파일·64 KiB 제한·명시적 lookup 조합.
- [bootstrap](../internal/bootstrap/runtime.go): API/Worker 모두 기존 cfg 검증·pool/listener 시작 전에 로딩.
- [.env.example](../.env.example): 실제 credential 없는 설정 이름/기본값, 필수 DB URL은 빈 값.
- [상세 문법](../docs/architecture/16-runtime-foundation.md): 우선순위·UTF-8/개행·quote/escape·중복/확장 정책.
- 개인 `.env`는 수정하지 않았다. 신규 dependency·업무 API·DB DDL/DML·새 ID 정책을 추가하지 않았다.

## 로컬 검사

portable Go 1.27.3/Windows, `CGO_ENABLED=0`, `GOPROXY=off`, `GOSUMDB=off`를 사용했다.
테스트 DB 환경변수를 제거했고 local DB fixture/서비스는 시작하지 않았다.

```sh
gofmt -w internal/platform/config/config.go internal/platform/config/dotenv.go internal/platform/config/dotenv_test.go internal/bootstrap/runtime.go
go build ./cmd/...
go vet ./...
go test -count=1 -timeout=90s -json ./internal/platform/config ./internal/platform/logging ./internal/architecture
go test -run=^$ -fuzz=FuzzDotEnvParser -fuzztime=5s -parallel=2 ./internal/platform/config
```

format/build/vet·선별 테스트 PASS. pass event 32개/말단 29개, 테스트 skip 0개다.
logging package의 `[no test files]`는 테스트 통과 개수에 포함하지 않는다. fuzz의 실행 결과는 PR 검증에 기록한다.
우선순위·role·빈 process 값·전역 환경 비변경·BOM/CRLF·크기 경계·중복/quote/NUL/encoding·안전한 오류와
중첩 internal/import 경계를 검증했다. [테스트](../internal/platform/config/dotenv_test.go)는 temp 파일을 사용한다.

## 실제 binary 검사

API와 Worker를 각각 빌드하고 임시 실행 디렉터리에서 아래 4개씩, 총 8개 사례를 확인했다.
환경의 기존 `TRADING_REVIEW_*`는 검사 child process에서만 제거하고 synthetic 값만 사용했다.

| 사례 | 결과 |
|---|---|
| .env에 형식이 잘못된 synthetic DB URL | 파일 로딩 후 `RUNTIME_FAILED`, 종료 1 |
| 위 파일 + process의 invalid log level | process 우선 검증에서 `CONFIG_INVALID`, 종료 1 |
| 문법이 잘못된 .env | `CONFIG_INVALID`, 종료 1 |
| .env 부재 + process의 malformed DB URL | 파일 부재 허용 뒤 `RUNTIME_FAILED`, 종료 1 |

malformed DB URL은 pgx 설정 파싱에서 거절되므로 DB 연결·listener가 시작되지 않는다.
로그에 URL·marker·파일 원문·임시 private path가 포함되지 않음을 확인했다. 이 검사는 실제 credential·
정상 DB 연결 또는 business readiness 검증이 아니다. 8개 모두 PASS다.

## 범위와 후속

Linux CI의 기존 필수 PostgreSQL/race 검사는 PR에서 별도 확인한다. local 전체 DB/race·부하·E2E·
배포 secret 공급은 이번 로컬 검증에 포함하지 않았다. 기존 읽기/Worker standby 동작과 migration 보류는 유지한다.
다음은 실제 쓰기 소비자와 Snowflake·node/재기동 운영 규칙·Account/Book 생성/복원·Store/Guard/CAS를 나누어 구현한다.
