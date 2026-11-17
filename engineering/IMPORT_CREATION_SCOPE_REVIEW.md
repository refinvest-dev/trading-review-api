# CreateImportSession 착수 범위 검토 기록

검토일: 2026-11-17. 문서 작업이며 새 업무 구현·제품 후보 채택·DB 실행은 수행하지 않았다.
[착수 범위](../docs/design/import-create-implementation.md)의 source 차이·CIS-G01~06·미실행 CIS-A01~12와 함께 읽는다.

## 기준과 관측

| 저장소 | 기준 SHA / 이번 조사 |
|---|---|
| Go | `5a398b9a1293fb6c90190f4cbb15005924c956e6`, 가독성 PR #91 병합 확인. Account/Book 생성·단건/목록 및 Tx/ID 기반 존재, Import 업무 코드는 없음 |
| Context | `05113497520c9425d9ec9f130d5902797adefac1`, ADR-072·ADR-083·API §5.1/현재 OpenAPI·Acceptance·ADR-076/IC-P02/03와 replay 후보 대조 |
| Core | `f7fe434a8d65d0d826d9750da0272cb04f8189a5`, Create service/CQ/req·Session New/restore/raw 삭제·policy/VersionPins port·helper·Session Store/row·V2/V3 source 대조 |

Go의 가독성 병합/기존 CI 통과는 Import 구현·계약 채택 증거가 아니다. 과거 Import 리뷰의 고정 SHA를 덮어쓰지 않고 현재 좁은 조사와 연결했다.
관련 제품 정책/서비스 소유권은 Context, 이번 구현 후보 배치·실행/Store 경계는 Go 소유다.

## 핵심 확인

- 현재 Core POLICY는 고정 V1이고 Create fingerprint에 resolved policy와 reference 또는 빈 문자열을 넣는다.
  currentJson은 신규 Session 분기에서만 호출한다. 원 mapping/pin 복구와 future current 변경을 구현 중 임의 해결하지 않는다.
- currentJson 비공백 검사는 exact VersionSet의 구조/지원/실행 가능성을 증명하지 않는다. provider 구현·정본 profile과 후속 수용이 필요하다.
- clientRequestReference는 Create fingerprint에 참여하지만 Session entity/생성 필드에는 별도 저장되지 않는다.
  원문을 복구할 수 있다고 가정하거나 불필요한 새 개인정보 column을 추가하지 않는다. UTF-16 길이와 공개 maxLength의 차이도 분리했다.
- known replay는 생성 상태가 진전됐을 수 있다. RECEIVED-only 복원으로 advanced Session을 손상시키거나 신규 생성 기본값으로 채우지 않는다.
- raw-only는 Session deletionPending과 다르다. generation 증가·Artifact 부재만으로 full Session 삭제를 선언하지 않는다.
- Core V3 active unique는 NormalizationRun에 속한다. Book별 한 RECEIVED Session 제약으로 옮기지 않는다.
- ADR-083은 metadata만 채택했다. Import write/known replay archive 정책과 실제 authority/HTTP 전환은 자동 승인되지 않는다.

## 변경과 검사

착수 범위 1개와 이 기록을 추가하고 업무 지도·Import Use Case 진입점·준비도·구현 현황을 연결했다.
Go source·go.mod/go.sum·DDL/OpenAPI·Core/Compute/Web/integration 제품/실행 파일을 변경하지 않는다.

실제 검사는 변경 Markdown의 상대 링크/anchor·고정 source SHA/path·fence·공백·허용 diff와
기존 Go/그 밖의 추적 파일 hash·사용자/환경 파일·비대상 저장소 상태 보존이다. 검사 결과는 PR 생성 전 확인한다.
로컬 helper/상태 기록은 integration ignored `.integration-data/`에만 보관하며 제품 문서 복제 체계로 사용하지 않는다.

미실행: CIS-A01~12, 새 Domain/Application/Store/HTTP/Worker, Core JVM·VersionPins runtime 수용,
실제 SQL/잠금/동시성·UNKNOWN·registry·Unicode consumer·E2E/부하·DB/ID/단일 writer/복구 인계.
문서 PR의 기존 Go CI가 성공해도 위 새 Import 수용을 실행한 것으로 해석하지 않는다.
