import { type IconName, iconPaths } from '@shared/icons';
import Svg, { Path } from 'react-native-svg';

export type { IconName };

export function Icon(props: {
  name: IconName;
  size?: number;
  color: string;
  weight?: number;
}) {
  const { name, size = 22, color, weight = 1.8 } = props;
  return (
    <Svg
      width={size}
      height={size}
      viewBox="0 0 24 24"
      fill="none"
      stroke={color}
      // Dots are drawn as the round ends of lines without length.
      strokeWidth={name === 'more' ? 3 : weight}
      strokeLinecap="round"
      strokeLinejoin="round"
      accessibilityElementsHidden
      importantForAccessibility="no-hide-descendants"
    >
      <Path d={iconPaths[name]} />
    </Svg>
  );
}
