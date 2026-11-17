# ImportSession 생성 Domain 검증

검증일: 2026-11-18. Go 기준 `05698785f024697379b2eb4fd682f620b947a1a5`, Context `988ba63b9f0eecb8d9cdf83845964ea8d5d30029`, Core `f7fe434a8d65d0d826d9750da0272cb04f8189a5`.
선행 Context #82/Go #93 병합과 local/remote main 일치를 확인한 뒤 사용자의 Domain-first 구현 진행 요청에 따라 작업했다.
[실제 모델](../docs/architecture/29-import-session-creation-model.md)·[착수 범위](../docs/design/import-create-implementation.md)를 따른다.

## 구현 범위와 보존

Session 자체 private state·typed ID·New/private validate·CreationSnapshot, 명시 typed Policy/Versions와 input/output deep copy를 구현했다.
기존 IANA catalog는 실제 두 Domain 소비자를 위해 timezone leaf로 이동했다. 598개/고정 SHA-256과 판정 의미를 보존하고 Book의 기존 helper 호출자는 유지했다.
catalog 테스트도 해당 leaf로 이동하고 기존 Book 생성/복원/조회·Application/DB 경로를 회귀 검증했다.

이번 Snapshot은 신규 Insert 경계다. Artifact/Run/Revision·진전 상태와 legacy 데이터의 전체 Restore를 구현하지 않았다.
새 포트/Application/Store/provider·HTTP/Worker·DDL·기존 사용자 DB를 추가/변경하지 않았다.
원 reference/key·fingerprint·canonical hash/VersionSet bytes·ACK/접근 정책을 새로 계산하거나 바꾸지 않는다.
테스트의 pin/hash/digest는 synthetic 구조 검사용이며 canonical oracle·등록 승인·실제 Compute 지원 증거가 아니다.

## 실제 검증

| 검사 | 결과 |
|---|---|
| format/module/build/vet | 변경 Go 파일 gofmt·go mod tidy -diff·API/Worker build·전체 vet 통과 |
| 새 모델·기존 Domain/경계 | 145개 test/subtest pass·실패/skip 없음 |
| 전체 Windows 회귀 | 두 번 실행했으며 각각 기존 DB fixture/HTTP socket 오류로 실패. 아래 실패·재실행 기록 참고 |
| asset | IANA 이름 598개, 이전/이후 SHA-256 `f19bc5fd1c91d82ab3385221111534039d5d703397f9a71e5c20678720992738` 일치 |
| 변경 통제 | 허용 diff·링크/anchor·기존 비대상 파일·사용자/환경 파일 보호 |

신규 importing package는 최상위 8개 그룹·하위 79개로 87 pass event다. 기존 Domain/아키텍처를 포함한 targeted 합계는 위 145개다.

상위/하위 pass event 합계이며 독립 제품 시나리오 수를 뜻하지 않는다. 로컬은 CGO=0으로 race를 실행하지 않았고 PR exact head CI의 race/필수 DB 결과는 별도로 확인한다.
DB 회귀는 loopback refinvest_integration의 owned fixture schema만 사용한다. 새로운 Import SQL·migration/운영 데이터는 실행하지 않았다.

### 최초 전체 실행의 DB 연결 실패

첫 전체 실행은 기존 experiments/transactions/modulebound의 TestSessionAndArtifactParentRelationshipsAreRechecked가
fixture DB 연결 단계에서 Windows socket bind 오류로 실패했다. 업무 assertion까지 도달하지 못했으며 그 실행을 성공으로 기록하지 않았다.
원인은 확정하지 못했다. 원 로그/실패 event를 별도로 보존했고 같은 설정으로 해당 테스트를 재실행해 1 pass/실패 0을 확인했다.
전체 재실행에서는 위 DB 테스트를 포함한 PostgreSQL 테스트가 통과했으나, 변경하지 않은 internal/platform/httpserver의
TestDrainWaitsForAcceptedHandlerBeforeReturning·TestDrainDeadlineCancelsAndJoinsCooperativeHandler가 같은 종류의 Windows listen 오류로 실패했다.
두 번째 원 로그/실패 event도 별도 보존했고 HTTP package 개별 재실행은 통과했다. 두 전체 실행을 성공으로 합산하지 않는다.
해당 DB 실험·HTTP server source/test는 기준 commit과 동일함을 hash로 확인했다. PR exact head의 Linux/필수 PostgreSQL/race CI를 별도로 확인한다.
테스트 skip·DB/CI 설정 변경이나 연결 오류를 숨기는 retry 로직은 추가하지 않았다.

## 확인한 성질과 남은 수용

- 2^53 초과/MaxInt64 ID·부모 Book/owner 계승, 독립 timezone·명시 instant/정밀도 보존, 부모 pointer/metadata 비변경.
- nil/zero/inactive Book·입력/시각·누락/가변 alias pin·손상 creation 상태 거절과 부분 Snapshot 억제.
- 모든 필수 version 구성·lowercase hash 형식·선택 Analytics/명시 empty terms·mutable map/pointer 복사 검증.
- field source를 구분하는 App 오류 mapping·현재 DB Guard/Member 권위·provider 등록/실행 지원은 구현하지 않았다.

CIS-A01의 신규 Domain 부분과 일부 입력/Book 값 경계만 검증했다. CIS-A02의 request key/reference·strict JSON,
CIS-A03의 실제 authority·CIS-A04의 전체 현재 Account/Book/삭제 Guard와 CIS-A05~12의 replay/DB/UNKNOWN 수용은 완료하지 않았다.
새 canonical hash/legacy Restore·actual provider·HTTP/Core relay·Compute/Storage·부하/E2E·DB/ID/backup/단일 writer 운영 인계는 미실행이다.
기존 CI/DB 회귀 통과를 위 미구현 범위의 수용 성공으로 해석하지 않는다.
