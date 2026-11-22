# Import pin config/명시 bootstrap 준비 — 격리 검증

작성일: 2026-11-23. 기준 main `70f7942ac8ae9713b9f1d2b510ff269f130e601a`(Go #117 병합 확인).
[36번 구현](../docs/architecture/36-import-bootstrap-preparation.md)과 [runtime 설계](../docs/design/import-pin-runtime-integration.md)를 연결한다.
이 기록은 실제 Main/HTTP/Worker 활성화·운영 공급/권위·DB 인계 수용 완료가 아니다.

## 실제 변경

- [config/importpins.go](../internal/platform/config/importpins.go): 별도 typed ImportPins·명시 loader 두 종류, 필수 네 입력·경로/anchor/duration 검증·값을 숨긴 오류/LogValue.
- [dotenv.go](../internal/platform/config/dotenv.go): 기존 private parser를 바꾸지 않고 lookup overlay 조합을 공유한다. 기존 runtime LoadWithDotEnv의 process/파일/기본값·명시 empty·오류 동작을 유지한다.
- [bootstrap/importing.go](../internal/bootstrap/importing.go): 유한 startup parent·child 예산, root installer→root Create 조립. pool/Runner를 빌려 쓰며 실제 build/NextID/clock/authority/replay budget을 명시 전달한다.
- [실제 통합 검사](../internal/modules/tradingrecord/tests/integration/importcreate/bootstrap_test.go): synthetic 설치 fixture를 기존 installer 시험과 공유한다. Main/runtime.go·root/Domain/Application/Port/SQL·Schema·의존성·환경 파일은 변경하지 않았다.

## IRT별 실제 범위와 남은 조건

| ID | 실제 검사/판정 |
|---|---|
| IRT-A01 | 전용 설정 4개의 누락/empty/blank·부분 설정·상대/비정규/NUL/UNC/device path·bad digest/duration·값 비노출/LogValue 검증. .env/process override와 명시 empty·optional file·malformed file 검증. API/Worker health-only config는 pin을 소비하지 않음 |
| IRT-A02 | nil/unbounded/canceled parent 거절·expired parent/짧은 child deadline 실패·nil capability·ID/authority 미호출 확인. 성공 후 파일/디렉터리 rename으로 handle 반환 확인. 실패 후 borrowed pool Ping/업무 row 부재 확인. 실제 Main 전체 startup parent·listener 전 실패/소유 pool 정리 경로를 새로 연결한 시험은 아님 |
| IRT-A03 | 준비 parent 취소·approval와 artifact directory 이동 뒤 별도 요청 Context의 신규 Create·원 key replay·다른 key 신규 Create 성공. snapshot과 요청 수명 분리·per-request 파일 재조회 없음 확인 |
| IRT-A04 | actual build 누락/서로 다른 synthetic Compute digest·잘못된 승인 record에서 준비 실패. 실제 배포 실행물/image 측정·운영 report/권위 검증은 미실행 |
| IRT-A05 | 준비 함수의 ID/clock/authority 미호출, known receipt replay의 ID 미재발급·원 binding·현재 Guard/authority 재검사 확인. 기존 replay-only fence/UNKNOWN 시험은 전체 회귀에 포함. 새 receipt-only runtime/조회 endpoint는 만들지 않음 |
| IRT-A06 | 이 준비 함수는 Next/초기화/seed를 호출하지 않음. 이전 [Snowflake 구현 검증](SNOWFLAKE_ALLOCATION_VERIFICATION.md)을 유지. 실제 registry/legacy high-water·권한/reset/restore는 별도 |
| IRT-A07 | 잘못된/부분 pin 입력에도 기존 health-only API/standby Worker 조립 가능·업무 route 미등록 검사. 실제 업무 준비 상태·live route·운영 회수/차단은 미연결 |
| IRT-A08 | 실제 파일/config/bootstrap/root/전용 DB 경로까지 in-process 통합. 실제 JWT/서비스 인증·Core/Compute/Web HTTP consumer·E2E는 미실행 |

ActualBuilds fixture는 보호된 운영 측정/승인 근거가 아니다. pool 비폐쇄는 빌린 자원 소유권의 보존이며 실제 운영 pool 접근/DDL/권한을 인증한 결과가 아니다.
Context timeout을 임의 blocking filesystem syscall의 강제 중단으로 해석하지 않는다. slow I/O 중간 취소/Close fault는 기존 installer 시험 범위와 구분한다.
설정 파일 접근의 parser/64 KiB 제한과 설치 파일의 no-follow/예산·Close는 기존 구현을 재사용한다.

## 실행 결과

Go 1.27.3·Windows·CGO_ENABLED=0. loopback refinvest_integration의 test-owned 고유 schema만 사용했고 실제 credential/DB URL은 출력하지 않았다.
pass 수는 go test -json의 Test pass event 수이며 subtest를 포함한다.

| 검사 | 결과 |
|---|---|
| config/bootstrap/Import Create 대상 3 packages | 167 pass, fail/skip 0 |
| 최종 전체 go test -json -count=1 -p=1 -timeout=3m ./... | 1451 pass, fail/skip 0 |
| 별도 architecture 검사 | 31 pass, fail/skip 0 |
| go build ./cmd/...·go vet ./... | 성공 |
| 전체 Go format·임시 modfile tidy -diff | checkout newline 정규화 후 gofmt 일치·tidy 차이 없음 |

대상 검사 후 clock 미호출 assertion과 테스트 설정 문자열의 가독성/GoDoc만 보완했고 최종 전체 검사는 그 뒤 실행했다.
로컬 전체 검사는 기존 Windows 병렬 접속 불안정 기록에 따라 처음부터 -p=1을 사용했다. 과거 실패를 지우거나 해결했다고 보지 않는다.
Linux race/필수 PostgreSQL·정적 공급 검사는 최종 PR head CI에서 따로 확인한다.
문서 링크/anchor·고정 source·공백·변경 범위와 사용자/환경 파일 20개 hash·다른 저장소 보존도 검사한다.
도우미/상세 log는 integration의 ignored .integration-data에만 보관하며 제품 코드/문서를 integration 정본으로 복제하지 않는다.

## 남은 연결

실제 승인 catalog/build/report·mount/ACL과 actual measurement의 주입 경로, issuer/Member current authority·consumer wire,
TR target/history/legacy schema·ID registry/seed/restore를 확인해야 한다. 아직 충족되지 않은 값을 허용 callback이나 합성 build로 채워 Main을 켜지 않는다.
Main 전체 startup·필수 capability 실패의 listener/readiness·pool 정리·drain/join 연결은 별도 구현/검증 단위다.
새 env enable flag·일반 DI container·fallback 공급·운영 seed/migration·실제 DB/role 변경은 포함하지 않았다.
