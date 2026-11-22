# Import pin 소비자 정책 재검토와 확정

기준일: 2026-11-22. Go main `4b313cd7c2894c6306c7bce2f74fa46787cbea83`(#107 병합), Context `61f29035bbb1547af0be4a6d98a1f99f600d4828` 기준이다.
사용자의 “한 번 더 논의 후, 관련 정책 확정” 요청에 따라 [내부 소비자 계약](../docs/design/import-pin-consumer-contract.md)을 확정했다.
이번 변경은 Go 문서다. Context 제품 정책/ADR·Go runtime·DDL·wire를 변경하지 않는다.

## 정본과 현재 source 대조

| 근거 | 실제 source 상태 | 확정한 후속 |
|---|---|---|
| [ADR-084/085](https://github.com/refinvest-dev/context/blob/61f29035bbb1547af0be4a6d98a1f99f600d4828/docs/DECISIONS.md#adr-085--import-pin-hash-terms-snapshot-and-approval-provenance) | 원 policy replay·현재 Guard·신규 승인 출처/terms를 원 Session/mapping과 같은 Tx에 고정 | 공개 hash/API/legacy 규칙을 바꾸지 않고 내부 저장 값/흐름 구체화 |
| [Selection](https://github.com/refinvest-dev/trading-review-api/blob/4b313cd7c2894c6306c7bce2f74fa46787cbea83/internal/modules/tradingrecord/internal/port/outbound/importpins/pins.go) | Policy/Versions/raw JSON만 포함 | PinnedValues와 Native 신규 PreparedSelection 분리 |
| [receipt/Store Port](https://github.com/refinvest-dev/trading-review-api/blob/4b313cd7c2894c6306c7bce2f74fa46787cbea83/internal/modules/tradingrecord/internal/port/outbound/persistence/import_creation.go) | receipt가 provider Selection 재사용. Insert(Session,raw), Complete(owner,key,id,fp) | receipt에 준비 payload를 넣지 않고 원 provenance 읽기. Insert/Complete의 binding 보장 강화 |
| [Application](https://github.com/refinvest-dev/trading-review-api/blob/4b313cd7c2894c6306c7bce2f74fa46787cbea83/internal/modules/tradingrecord/internal/application/importing/application.go) | preflight miss 뒤 provider/ID 실패는 최종 fence 확인 없이 바로 종료 | 요청 예산 안 replay-only 확인 1회. 기존 승자 복구·miss clean rollback |
| [PostgreSQL Store](https://github.com/refinvest-dev/trading-review-api/blob/4b313cd7c2894c6306c7bce2f74fa46787cbea83/internal/modules/tradingrecord/internal/adapter/outbound/postgres/importing/store.go) | bound fence/Insert ID 확인. Complete의 EXISTS는 Session 존재만 확인 | 원 pin/Origin도 같은 inserted binding으로 확인. archive/출처를 Application별 repository 호출로 분산하지 않음 |
| [receipt reader](https://github.com/refinvest-dev/trading-review-api/blob/4b313cd7c2894c6306c7bce2f74fa46787cbea83/internal/modules/tradingrecord/internal/adapter/outbound/postgres/importing/receipt.go) | 기존 구조 codec으로 원 JSON decode. Origin/legacy proof 없음 | native read profile/binding과 입증된 과거 해석 분리. nil→legacy 금지 |
| [조립 오류 번역](https://github.com/refinvest-dev/trading-review-api/blob/4b313cd7c2894c6306c7bce2f74fa46787cbea83/internal/modules/tradingrecord/import_wiring.go) | commit UNKNOWN/cleanup·기존 safe error 번역. 새 내부 miss 신호 계약 없음 | 내부 miss 전달과 clean rollback 판별을 함께 설계하고 장애를 miss/원 준비 오류로 덮지 않음 |

`NewImportCreator`/`ResolvePins`의 현재 source 소비는 조립 및 importcreate integration tests에서 확인했다.
이 관측은 외부 배포/consumer 부재 증명이 아니다. 실제 코드 변경 시 호출부와 공개 조립 signature를 다시 확인한다.

## 재검토에서 보완한 사항

1. 공통 pin 타입과 신규 승인 준비를 합치면 원 receipt가 current provider/전체 catalog를 요구하기 쉬워 역할을 분리했다.
2. provider 준비 실패 뒤 단순 재조회는 in-flight miss를 확정할 수 없어 원 namespace fence를 사용하는 replay-only 확인으로 한정했다.
3. AcquireFence는 잠정 row를 넣을 수 있다. miss callback을 nil로 끝내면 committed incomplete mapping이 생기므로 내부 control로 rollback을 필수화했다.
4. 내부 miss를 조립에서 전부 Unavailable로 감추면 fallback 판단을 할 수 없다. 반대로 miss를 먼저 처리하면 cleanup 실패가 가려진다. 두 문제를 함께 수용 항목으로 고정했다.
5. 원 결과 복구는 ID 공급에도 독립적이어야 하므로 preflight miss 뒤 ID 준비 실패도 같은 제한된 replay-only 범위로 정의했다. provider/ID를 재호출하지 않는다.
6. 준비 실패만으로 commit UNKNOWN을 새로 만들지 않고, 실제 원 Tx/확인 Tx의 불확실성과 취소/cleanup은 기존 오류 의미를 보존한다.
7. IPC-A01~14는 새 계약의 미실행 계획이다. 선행 실험 성공을 실제 Create/Store/provider 연결 수용으로 확대하지 않는다.

신규 Native 값의 기본 이름·책임, 원자성/replay·현재 Guard·에러 의미는 이번에 확정했다.
정확 field/accessor·Complete typed 인자 여부·내부 miss 표현은 구현 중 실제 소비자/오류 경계를 확인해 정할 수 있다.
형식 선택은 policy/legacy/wire 변경 허가가 아니다. 새 Aggregate/공통 부모/unused package를 만들 필요도 없다.

## 실제 검증과 미실행

문서의 정본/현재 source·고정 commit/path와 기존 논리/물리/공급/UNKNOWN 기록을 대조했다.
Markdown 283개·상대 링크 2,027개를 검사했다. 변경 문서 12개의 상대 링크 452개·anchor 8개와 고정 source path 24개·source anchor 4개가 유효하다.
fence/공백·문서만의 허용 diff를 확인했고, 환경/사용자 파일 20개 hash와 다른 저장소의 기존 상태·추적 파일을 보존했다.
이번에는 source/Go module/DB를 바꾸지 않으므로 로컬 Go/SQL·race·E2E를 새로 실행하지 않는다. PR CI의 기존 suite는 정확 head에서 별도로 확인한다.

미실행: IPC-A01~14의 새 값/복사/실제 binding·준비 실패 최종 fence·miss/cleanup 오류 번역·Native/legacy 실제 연결.
실제 approved catalog/build/report·Compute full terms·legacy inventory/decoder·전체 writer/삭제 control·target/history/backup restore·HTTP/권위/운영 수용도 남아 있다.

## 다음 작업

확정한 소비자 계약의 1번, 필요한 값·순수 생성/복사/binding 검증과 기존 조립 입출력 변경 범위부터 명시해 구현한다.
이 문서만으로 Store/provider/migration/HTTP를 연결하거나 기존 행을 Native로 표시하지 않는다.
