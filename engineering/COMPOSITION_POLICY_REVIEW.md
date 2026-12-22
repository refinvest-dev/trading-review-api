# 모듈 조립 정책 확정 검토

기준일: 2026-11-20. Go main `b666b86b6b211057abc2e212787cb8fa2b16240d`의 실제 조립/의존 검사와 기존 설계를 대조했다.
제품 정책 정본은 Context이며 이번 결정은 [Go ADR-0004](../docs/adr/0004-explicit-module-composition.md)·[09번 상세](../docs/architecture/09-composition.md)의 기술 정책이다.

## source에서 확인한 문제와 유지할 동작

| source | 확인 |
|---|---|
| [module.go](../internal/modules/tradingrecord/module.go) | Module·pool·New와 Account/Book 단건 Tx-bound Bind가 함께 있음 |
| [Account 생성](https://github.com/refinvest-dev/trading-review-api/blob/b666b86b6b211057abc2e212787cb8fa2b16240d/internal/modules/tradingrecord/account_wiring.go)·[목록](https://github.com/refinvest-dev/trading-review-api/blob/b666b86b6b211057abc2e212787cb8fa2b16240d/internal/modules/tradingrecord/account_list_wiring.go) | 일반 이름의 파일은 생성만 담당하고 목록은 operation별 별도 파일. 파일 기준 혼재 |
| [Book 생성](https://github.com/refinvest-dev/trading-review-api/blob/b666b86b6b211057abc2e212787cb8fa2b16240d/internal/modules/tradingrecord/book_wiring.go)·[목록](https://github.com/refinvest-dev/trading-review-api/blob/b666b86b6b211057abc2e212787cb8fa2b16240d/internal/modules/tradingrecord/book_list_wiring.go) | 동일한 배치. 생성 Store/ID/clock과 query Reader의 실제 의존성은 서로 다름 |
| [Import 조립](https://github.com/refinvest-dev/trading-review-api/blob/b666b86b6b211057abc2e212787cb8fa2b16240d/internal/modules/tradingrecord/import_wiring.go) | pin/ID 준비·Tx-bound Store·안전한 오류 연결. 실제 승인 provider/HTTP는 미연결 |
| [bootstrap ownerquery](../internal/bootstrap/ownerqueries.go) | 같은 Tx scope에서 Module.Bind(현재 `ownerread.Bind`). Tx별 capability 수명을 보존해야 함 |
| [의존 검사](../internal/architecture/boundaries_test.go) | 현재 production 직접 import 검사 존재. 새 composition 경계 전용 음성 사례/실제 이동 회귀는 추가하지 않음 |

Reader/Store 분리·생성/조회의 Tx/오류 차이는 유지한다. 이를 조립 파일마다 분리해야 할 근거로 확대하지 않는다.
root에 6개 파일이 있다는 숫자 자체를 결함으로 보지 않고, 기능/operation 기준 혼재와 향후 탐색/공개 표면 누적을 개선 대상으로 정했다.

## 확정한 정책

- 명시적 생성자/함수 DI 유지. 현재 Fx/Dig·Wire generator·전역 locator 도입 없음.
- bootstrap은 프로세스 자원/수명, root는 공개 진입점, 자기 internal/composition은 상세 연결.
- Account/Book/Import의 응집된 기능 파일을 기본으로 하고 operation별 자동 파일/package 분리 없음.
- root 메서드를 유지한 얇은 위임과 단방향 import. 공개 Options 소유·내부 인자 전달·기존 contract 재사용.
- 공유 객체와 요청/Tx-bound capability 수명 구분. 업무 Tx 밖 I/O/ID·UNKNOWN·Guard/원 replay 보존.
- 준비·객체 연결·실행·종료 분리. API/Worker의 필요 자원만 조립하고 실패/정리 책임 명시.

기업 자료는 설계 선택의 비교 자료다. 실제 사례·특정 프로젝트 관행을 전사/Go 전체 표준으로 확대하지 않는다.
ADR의 외부 링크는 이번 대화에서 공식 문서/공개 원문을 확인한 자료이며, 추후 상태가 변할 수 있는 main 링크와 고정 Kakao source를 구분한다.

## 이번 변경과 검증

ADR·09번 상세·01/10/14/22번 구조/의존/Tx/package 자료·agent/아키텍처 진입점·준비도/구현 현황을 함께 갱신한다.
전체 Markdown 268개·상대 링크 1849개와 변경 문서 12개의 상대 링크 282개·anchor 6개·고정 RefInvest source 4개를 검사했다. fence·공백·허용 변경 범위와 사용자/환경 파일 20개의 hash 보존 검사도 통과했다.
정책 채택과 구현 상태를 분리하며 현재 wiring 링크/동작 설명은 실제 코드에 유지한다.

이번에는 Go source·go.mod·DB/환경 설정·migration을 변경하지 않는다. 새 composition package/함수·공개 DTO·DI framework를 생성/설치하지 않는다.
Go 실행/SQL/동시성·HTTP/E2E·운영 검증을 새 정책의 실증으로 수행한 것은 아니다. 문서 PR CI는 기존 검사 범위로 읽는다.

## 후속 코드 정리 범위

1. 실제 Store/Application 조립을 internal/composition의 기능 파일로 이전하고 root API는 얇게 위임한다.
2. 생성/목록의 Port·Tx 함수·권한/오류 의미와 기존 공개 함수/Options·테스트 소비 경로를 유지한다.
3. 기존 단건 Bind도 자기 composition으로 위임하되 동일 실제 scope/Tx 수명을 유지한다.
4. adapter→composition·composition→root/bootstrap 등 의존 음성 사례와 전체 기존 회귀를 검증한다.
5. 코드 이동/검증 결과에 맞춰 현재 상태 지도를 갱신한다. 업무 route/provider·운영 인계를 묶어 활성화하지 않는다.

이번 사용자 요청은 조립 정책 확정이며 위 코드를 이미 이전했다는 보고가 아니다.
