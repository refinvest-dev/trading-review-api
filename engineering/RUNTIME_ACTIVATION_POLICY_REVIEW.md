# Startup·운영 활성화 정책 재검토

작성일: 2026-11-23. Go main `7dcd86b58f2cfc2fd3d9f25ac0c48bfe65d6ee59`(PR #118 병합)을 기준으로 확인했다.
사용자가 권고안의 재논의와 정책 확정을 요청해 [ADR-0007](../docs/adr/0007-capability-startup-and-activation.md)을 채택하고
[runtime 연결 문서](../docs/design/import-pin-runtime-integration.md)를 확정 정책으로 갱신했다. 이 변경은 Markdown만이다.

## source와 기존 결정 대조

| 고정 source | 확인한 사실·정책 반영 |
|---|---|
| [runtime.go](https://github.com/refinvest-dev/trading-review-api/blob/7dcd86b58f2cfc2fd3d9f25ac0c48bfe65d6ee59/internal/bootstrap/runtime.go) | open이 자기 startup parent를 취소하고 반환, Main은 health-only·API 기술 DB ready/Worker standby. 전체 startup 범위 확장은 미구현 |
| [PrepareImportCreator](https://github.com/refinvest-dev/trading-review-api/blob/7dcd86b58f2cfc2fd3d9f25ac0c48bfe65d6ee59/internal/bootstrap/importing.go) | 유한 parent/child·borrowed pool·root installer/Create 조립. pool 소유 cleanup과 개별 준비를 구분 |
| [pin config](https://github.com/refinvest-dev/trading-review-api/blob/7dcd86b58f2cfc2fd3d9f25ac0c48bfe65d6ee59/internal/platform/config/importpins.go) | 네 입력의 독립 loader/.env wrapper. 두 wrapper를 각각 호출하는 것만으로 동일 snapshot이 되는 것은 아님 |
| [Context 서비스 경계](https://github.com/refinvest-dev/context/blob/61f29035bbb1547af0be4a6d98a1f99f600d4828/docs/TRADING_REVIEW_SERVICE_BOUNDARY.md) | Core→Go HTTP·서비스 인증/서명 위임·Go 최종 소유권/Guard·같은 PostgreSQL/TR만 인계·Core TR writer 중단. 기존 경계 유지 |
| [Member authority 초안](https://github.com/refinvest-dev/context/blob/61f29035bbb1547af0be4a6d98a1f99f600d4828/docs/TRADING_REVIEW_MEMBER_AUTHORITY_DRAFT.md) | ADR-074 관련 상세는 미채택. Go 정책으로 token/TTL/키/철회/Member schema를 일괄 확정하지 않음 |

[ADR-0004](../docs/adr/0004-explicit-module-composition.md)의 명시 DI/root·내부 조립과
[ADR-0005](../docs/adr/0005-protected-import-pin-installation.md)의 독립 build/report/승인·불변 공급/실패 경계를 유지했다.
[ADR-0006](../docs/adr/0006-explicit-snowflake-state-provisioning.md)의 missing state 거절이 registry/seed/restore 수용을 대신하지 않는 한계도 보존했다.

## 재논의 후 확정

1. 한 번 선택한 설정과 단일 startup parent로 자원/필수 기능을 준비하고 공개 전 취소/만료를 확인한다. Context는 하드 실시간 syscall 강제 중단 장치가 아니다.
2. 소유 자원의 실패 역순 정리와 borrowed pool 비폐쇄를 구분한다. 정상 종료는 admission 중단·drain/join·Close이며 미종료 handler 경계는 기존대로다.
3. 초기 readiness는 local capability/기술 DB/draining이다. 사용자별 authority/소유권/Guard는 요청에서 확인하며 authority 장애는 허용하지 않는다.
4. Create ready에 원격 Compute liveness를 추가하지 않는다. exact 지원 승인과 후속 실행 admission의 지원/가용성/차단은 별도 검증한다.
5. 실제 실행물 식별·support report·approval record를 분리하고 해당 기능의 인증/wire·DB/ID·writer 인계 증거를 확보한 범위만 활성화한다.
6. 기술 Main 수명 구현과 실제 Import HTTP 활성화를 나눈다. 관련 gate를 유지하되 무관한 업무 전체 완료를 격리 개발/단일 기능 활성화 조건으로 확대하지 않는다.

## 실제 검사와 미실행

이번 작업은 문서/source 읽기 대조·PR #118 병합/Git 상태 확인과 Markdown 링크/anchor·고정 source 경로·fence·공백·허용 변경 범위 검사다.
기존 사용자/환경 파일 20개의 hash와 다른 다섯 저장소의 수정/untracked·branch/HEAD를 보존한다. local helper/기록은 integration의 ignored .integration-data에만 둔다.
최종 PR head CI는 해당 PR의 실제 결과로 확인한다. [이전 bootstrap 격리 검증](IMPORT_PIN_BOOTSTRAP_VERIFICATION.md)의 1451 pass/CI를 새 Main 수용으로 재분류하지 않는다.

Go 코드/환경/의존성·Schema·제품 Context·Core/Compute/Web/integration 추적 파일은 변경하지 않는다.
새 로컬 Go/SQL/HTTP/E2E·실제 build 측정/report 발행·target DB 조사/DDL/seed/role·writer 중단·운영 활성화는 실행하지 않았다.
Main 단일 설정/startup·취소/실패 listener 정리·등록 capability readiness·소유 pool cleanup·drain/join 수용은 후속 구현 범위다.
Context 보안/wire 상세의 채택과 실제 권위/consumer, 운영 digest/node/role/history·복구 수용도 계속 남아 있다.
