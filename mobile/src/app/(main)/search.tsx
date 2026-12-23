import { useLocalSearchParams } from 'expo-router';

import { SearchPage } from '@/components/search-page';

export default function SearchScreen() {
  const { of } = useLocalSearchParams<{ of?: string }>();
  return <SearchPage of={of} />;
}
