# Go 구현 ADR

이 디렉터리는 Go 저장소가 소유하는 구현 기술 결정이다. 제품 도메인·wire·보존 정책의 정본인
context ADR을 복제하거나 대체하지 않는다. 제품 의미를 바꾸는 결정은 context에서 먼저 한다.

| ADR | 상태·범위 |
|---|---|
| [0008 업무 모듈 안의 기능 package](0008-feature-packages-within-a-module.md) | 채택. 기능별 공개 조립 package와 자기 `internal`·import 방향. `tradingrecord`의 `deletion`·`normalization`·`importing`·`ownerread`·`account`·`book`과 `analysis`의 `deletion`·`input`에 적용하며 다른 기능 확대는 별도 |
| [0007 기능별 startup·운영 활성화](0007-capability-startup-and-activation.md) | 정책 채택. 단일 설정/유한 startup·소유 cleanup·실패/종료·readiness와 요청 권위 분리·관련 활성화 증거. Main/운영 연결은 미구현 |
| [0001 Transaction-bound capabilities](0001-transaction-bound-capabilities.md) | 구현 방향 채택. production Runner/API/Worker 구현·배포 완료는 아님 |
| [0002 Durable Snowflake 발급](0002-durable-snowflake-allocation.md) | 기존 per-ID Tx/형식 유지. 정상 경로의 자동 INSERT 정책은 ADR-0006으로 대체, 정상 Next/fixture·소비자 회귀 격리 구현 |
| [0006 명시적 Snowflake state 준비](0006-explicit-snowflake-state-provisioning.md) | 정책 채택. Next 기존 row 전용·ErrState·초기화/seed 분리·reset/restore 한계. [35번](../architecture/35-snowflake-allocation-lifecycle.md)·[검증/잔여 범위](../../engineering/SNOWFLAKE_ALLOCATION_VERIFICATION.md). 운영 준비/seed 도구는 별도 |
| [0003 Manifest 기반 Import pin 공급](0003-manifest-backed-import-pins.md) | 공급/조립·legacy 읽기 경계 채택. 실제 provider·manifest/DB 수용은 후속 |
| [0005 보호된 Import pin 설치·승인](0005-protected-import-pin-installation.md) | 기술 정책 채택. local read-only 공급·exact approval record·실제 build/독립 report·실패/교체. [local installer 격리 구현](../architecture/34-import-pin-installer.md) 완료. 실제 승인/운영은 별도 |
| [0004 명시적 DI와 모듈 조립](0004-explicit-module-composition.md) | 채택. root 공개 API·internal/composition·기능별 파일·객체/Tx 수명. [기존 TR 조립 이전/회귀](../../engineering/COMPOSITION_REFACTOR_VERIFICATION.md). 다른 업무/운영 활성화는 별도 |

결정 상태와 실제 코드/환경 검증 범위를 구분한다. 이후 구현이 불일치하면 결정 변경 또는 구현
수정 근거를 남기며 미검증 제약을 조용히 삭제하지 않는다.
