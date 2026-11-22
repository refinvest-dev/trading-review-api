# Import pin runtime 연결 준비도 리뷰

작성일: 2026-11-23. Go main `f88c1fbb9a86a2564fe0636308e17010096e8dda`(installer PR #114 병합)를 기준으로 조사했다.
[연결 설계/우선안](../docs/design/import-pin-runtime-integration.md)을 작성했다. 이번 변경은 문서만이며 runtime/HTTP 활성화가 아니다.

## source에서 확인한 사실

| source | 현재 사실 / 연결의 한계 |
|---|---|
| [bootstrap/runtime.go](https://github.com/refinvest-dev/trading-review-api/blob/f88c1fbb9a86a2564fe0636308e17010096e8dda/internal/bootstrap/runtime.go) | Main은 dotenv/config→Run/open→pool/Runner→health mux. pin/Import Creator 미연결. open의 startup Context는 반환 시 취소됨 |
| [config](https://github.com/refinvest-dev/trading-review-api/blob/f88c1fbb9a86a2564fe0636308e17010096e8dda/internal/platform/config/config.go)·[dotenv](https://github.com/refinvest-dev/trading-review-api/blob/f88c1fbb9a86a2564fe0636308e17010096e8dda/internal/platform/config/dotenv.go) | role/DB/기술 timeout만 해석. process 값 우선·명시 empty·값 비노출. pin 후보 key는 현재 인식하지 않음 |
| [root importing.go](https://github.com/refinvest-dev/trading-review-api/blob/f88c1fbb9a86a2564fe0636308e17010096e8dda/internal/modules/tradingrecord/importing.go)·[내부 공급 조립](https://github.com/refinvest-dev/trading-review-api/blob/f88c1fbb9a86a2564fe0636308e17010096e8dda/internal/modules/tradingrecord/internal/composition/import_supply.go) | NewInstalledImportPinResolver/ImportPinInstallationOptions로 명시 준비·안전한 오류. env·서버 시작과 별개 |
| [Create 조립](https://github.com/refinvest-dev/trading-review-api/blob/f88c1fbb9a86a2564fe0636308e17010096e8dda/internal/modules/tradingrecord/internal/composition/importing.go) | pool/Runner·NextID·Now·AuthorizeOwner·ResolvePins·replay budget 필수. 실제 권위·ID 운영 안전성을 생성자 형식 검사로 증명하지 않음 |
| [Application](https://github.com/refinvest-dev/trading-review-api/blob/f88c1fbb9a86a2564fe0636308e17010096e8dda/internal/modules/tradingrecord/internal/application/importing/application.go)·[recovery](https://github.com/refinvest-dev/trading-review-api/blob/f88c1fbb9a86a2564fe0636308e17010096e8dda/internal/modules/tradingrecord/internal/application/importing/recovery.go) | current authority/parent·원 key preflight 뒤 필요한 준비/ID·최종 Tx. 준비 실패 뒤 원 fence replay-only 확인. 신규 snapshot 성공을 known receipt 조건으로 삼지 않음 |
| [Snowflake](https://github.com/refinvest-dev/trading-review-api/blob/f88c1fbb9a86a2564fe0636308e17010096e8dda/internal/platform/identity/snowflake.go) | missing state에 (-1,0) INSERT가 있음. per-node Tx와 constructor 검사는 legacy seed/registry·reset/restore 통제를 대신하지 않음 |
| [Import test schema](https://github.com/refinvest-dev/trading-review-api/blob/f88c1fbb9a86a2564fe0636308e17010096e8dda/internal/modules/tradingrecord/tests/integration/importcreate/schema_test.go)·[fixture](https://github.com/refinvest-dev/trading-review-api/blob/f88c1fbb9a86a2564fe0636308e17010096e8dda/internal/modules/tradingrecord/tests/integration/importcreate/fixture_test.go) | disposable schema·synthetic authority/ID·원 fixture 사용. 운영 install/upgrade schema/history 검증이 아님 |
| [installer 연결 테스트](https://github.com/refinvest-dev/trading-review-api/blob/f88c1fbb9a86a2564fe0636308e17010096e8dda/internal/modules/tradingrecord/tests/integration/importcreate/installer_test.go) | 실제 파일→resolver→전용 PostgreSQL Create/receipt. 승인 파일은 synthetic authority이며 실제 최종 build/report 측정 경로가 아님 |

Core `6ff004abb48bb33f8ad9b4122b9542f7285e1e7e`, Compute `34dd189b458e379522014b68ef0a051e771b00d8`, Context `61f29035bbb1547af0be4a6d98a1f99f600d4828`을 현재 local HEAD로 확인했다.
Context [서비스 경계](https://github.com/refinvest-dev/context/blob/61f29035bbb1547af0be4a6d98a1f99f600d4828/docs/TRADING_REVIEW_SERVICE_BOUNDARY.md)·
[Create 정책](https://github.com/refinvest-dev/context/blob/61f29035bbb1547af0be4a6d98a1f99f600d4828/docs/TRADING_REVIEW_IMPORT_CREATE_POLICY.md)과 기존
[Authority 계획](CORE_AUTHORITY_IMPLEMENTATION_PLAN.md)·[DB 인계](DATABASE_HANDOVER.md)·[ADR-0002 T04](../docs/adr/0002-durable-snowflake-allocation.md#t04-후속-source-확인-초기화-gate와-현재-구현)를 함께 대조했다.
Compute [identity bridge](https://github.com/refinvest-dev/compute-api/blob/34dd189b458e379522014b68ef0a051e771b00d8/src/refinvest/contracts/normalization/identity.py)의 source 지원 비교와 실제 배포 실행물 지원 증거도 구분했다.
소스 조사로 저장소 밖의 모든 배포물·실제 승인 보고서가 없다고 단정하지 않는다.

## 판정과 이번에 구체화한 내용

1. **pin 파일 경로/env만 추가해 live Create를 켤 단계는 아니다.** 공급 비교 구현과 실제 운영 승인·요청 권위·DB/ID 인계를 구분했다.
2. config 후보 네 입력과 별도 actual build 확인 경로, 모듈 root 조립·startup parent/child budget·정리 순서를 명시했다.
3. 최초 필수 조립 실패의 listener 전 실패 우선안, 비사용 role 무 I/O, known receipt 유효성과 프로세스 가용성의 차이를 정리했다.
4. Snowflake 자동 state INSERT는 기존 T04 조건을 다시 확인한 것이다. 단순 startup row 존재 검사/권한 조정만으로 해결된다고 보지 않으며 G02의 초기화/정상 발급 계약을 다음 우선 검토로 제시했다.
5. IRT-G01~05와 미실행 IRT-A01~08을 정리했다. config/bootstrap 격리 구현·실제 승인/authority/DB 근거·HTTP 활성화를 구분했다.

위 startup/config 내용은 구현 우선안이며 새로운 보안/업무 정책의 채택 증거가 아니다.
ADR-0005의 공급/receipt 경계와 Context의 채택 범위를 유지하고 ADR-074 등 나머지 초안·새 mode/endpoint/code/hash/retention을 확대 채택하지 않았다.

## 실제 검사와 미실행

이번에는 저장소 문서/소스·Git/선행 PR 상태를 읽기 전용으로 확인했다.
변경 Markdown 11개, 전체 Markdown 299개·상대 링크 2,269개, 변경 링크 524개·anchor 11개·고정 source 경로 22개를 검사했다.
fence·공백·허용 변경 범위와 사용자/환경 파일 20개의 hash·다른 저장소 상태를 보존했다.
PR head CI는 해당 PR의 실제 결과를 따르며 로컬 ignored 문서 검사 기록과 구분한다.
코드·JSON Schema·fixture·의존성·.env.example·CI·DB는 변경하지 않는다. 설정 이름을 문서에 제시한 사실은 config parser 구현이 아니다.
새 Go/SQL/runtime/HTTP/E2E·보고서 생성·실행물 측정·권한/노드 초기화·운영 인계/회수 테스트는 실행하지 않았다.
기존 [installer 검증](IMPORT_PIN_INSTALLER_VERIFICATION.md)과 PR #114의 Linux/race·정적 CI 성공은 해당 구현 범위의 증거다.
Windows 병렬 접속 실패/직렬 성공 기록은 보존하며 새 runtime 수용 성공으로 확대하지 않는다.
